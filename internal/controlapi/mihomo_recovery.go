package controlapi

import (
	"context"
	"strings"
	"sync"
	"time"

	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/gateway"
)

const (
	mihomoRecoveryIdle       = "idle"
	mihomoRecoveryObserving  = "observing"
	mihomoRecoveryRecovering = "recovering"
	mihomoRecoveryFailed     = "failed"

	mihomoFailureProcessMissing    = "process_missing"
	mihomoFailureControllerRefused = "controller_refused"

	autoMihomoRecoveryInterval         = 5 * time.Second
	mihomoRecoveryHealthyConfirmations = 2
)

type mihomoRecoveryController struct {
	mu    sync.Mutex
	store *Store
	now   func() time.Time

	status          MihomoRecoveryStatus
	budget          mihomoRecoveryBudget
	faultCount      int
	healthyCount    int
	operationActive bool
	manual          bool
	stoppedAt       time.Time
	observedAbsent  bool
	local           string
	lastReason      string
	lastAttempt     time.Time
	checkLocal      func(context.Context, config.Config, gateway.Status) (string, error)
}

func newMihomoRecoveryController(store *Store) *mihomoRecoveryController {
	return &mihomoRecoveryController{store: store, now: time.Now, status: MihomoRecoveryStatus{State: mihomoRecoveryIdle}}
}

func (c *mihomoRecoveryController) snapshot() MihomoRecoveryStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.status
	out.Checks = c.faultCount
	out.Attempts = c.budget.Attempts
	out.Local = c.local
	if !c.budget.RetryAfter.IsZero() && c.budget.RetryAfter.After(c.now()) {
		next := c.budget.RetryAfter
		out.RetryAfter = &next
	}
	if !c.lastAttempt.IsZero() {
		at := c.lastAttempt
		out.LastAttempt = &at
		out.LastReason = c.lastReason
	}
	return out
}

func recoveryCooldown(attempts int) time.Duration {
	switch attempts {
	case 1:
		return 10 * time.Second
	case 2:
		return 30 * time.Second
	default:
		return 0
	}
}

// Legacy runtime states without a start time can only be identified in memory.
func (c *mihomoRecoveryController) saveBudgetLocked(b mihomoRecoveryBudget) bool {
	if c.store != nil && !c.budget.RuntimeStartedAt.IsZero() {
		if err := c.store.saveMihomoRecoveryBudget(b); err != nil {
			c.status = MihomoRecoveryStatus{State: mihomoRecoveryFailed, Error: err.Error()}
			return false
		}
	}
	return true
}

func (c *mihomoRecoveryController) resetLocked(startedAt time.Time) {
	c.status = MihomoRecoveryStatus{State: mihomoRecoveryIdle}
	c.budget = mihomoRecoveryBudget{RuntimeStartedAt: startedAt}
	c.faultCount = 0
	c.healthyCount = 0
	c.manual = false
}

// A failed stop may leave an active runtime for cleanup. Hold automatic
// recovery until that runtime disappears or a new gateway takes its place.
func (c *mihomoRecoveryController) cancelForStop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stoppedAt = c.now()
	c.resetLocked(c.budget.RuntimeStartedAt)
}

func (c *mihomoRecoveryController) observeRuntime(status gateway.Status) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if status.RuntimeState == "none" {
		if !c.observedAbsent && c.store != nil {
			if err := c.store.saveMihomoRecoveryBudget(mihomoRecoveryBudget{}); err != nil {
				c.status = MihomoRecoveryStatus{State: mihomoRecoveryFailed, Error: err.Error()}
				return false
			}
		}
		c.observedAbsent = true
		c.resetLocked(time.Time{})
		c.stoppedAt = time.Time{}
		return false
	}
	c.observedAbsent = false
	if status.StopRequested {
		c.resetLocked(status.RuntimeStartedAt)
		c.stoppedAt = c.now()
		return false
	}
	if !c.stoppedAt.IsZero() {
		// Stop can be accepted before the first status probe, or the helper
		// can fail before it records the stop in runtime state.
		if status.RuntimeStartedAt.Equal(c.budget.RuntimeStartedAt) ||
			(c.budget.RuntimeStartedAt.IsZero() && !status.RuntimeStartedAt.After(c.stoppedAt)) {
			return false
		}
		c.stoppedAt = time.Time{}
	}
	if !status.RuntimeStartedAt.Equal(c.budget.RuntimeStartedAt) {
		// Restore only the budget of this exact gateway lifetime. A quick
		// external stop/start can occur entirely between monitor ticks.
		var saved mihomoRecoveryBudget
		if c.store != nil {
			var err error
			saved, err = c.store.loadMihomoRecoveryBudget()
			if err != nil {
				c.status = MihomoRecoveryStatus{State: mihomoRecoveryFailed, Error: err.Error()}
				return false
			}
		}
		c.resetLocked(status.RuntimeStartedAt)
		if saved.Attempts > 0 && saved.RuntimeStartedAt.Equal(status.RuntimeStartedAt) {
			c.budget = saved
			c.status.State = mihomoRecoveryRecovering
			if saved.RetryAfter.IsZero() && saved.Attempts < mihomoRecoveryMaxAttempts {
				// The service exited before the previous operation reported completion.
				c.budget.RetryAfter = c.now().Add(recoveryCooldown(saved.Attempts))
				c.saveBudgetLocked(c.budget)
			}
		}
	}
	return true
}

func (c *mihomoRecoveryController) observeHealthy() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.operationActive {
		return
	}
	c.faultCount = 0
	if c.budget.Attempts > 0 || c.manual {
		c.healthyCount++
		if c.healthyCount < mihomoRecoveryHealthyConfirmations {
			c.status.State = mihomoRecoveryRecovering
			return
		}
		if !c.saveBudgetLocked(mihomoRecoveryBudget{}) {
			return
		}
	}
	c.resetLocked(c.budget.RuntimeStartedAt)
}

func (c *mihomoRecoveryController) observeUnknown() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.healthyCount = 0
	c.faultCount = 0
	if c.checkLocal != nil && !c.operationActive {
		c.local = "unknown"
	}
}

// Called with the local lifecycle lock held after confirming the sample is current.
func (c *mihomoRecoveryController) beginIfDue(reason string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.healthyCount = 0
	if !c.stoppedAt.IsZero() || c.operationActive || c.status.State == mihomoRecoveryFailed {
		return false
	}
	if c.status.Reason != reason {
		c.faultCount = 0
	}
	c.status.Reason = reason
	if c.budget.Attempts == 0 && !c.manual {
		c.status.State = mihomoRecoveryObserving
	}
	threshold := 1
	switch reason {
	case mihomoFailureControllerRefused:
		threshold = 2
	case gateway.FaultFrontDNS, gateway.FaultCoreDNS, gateway.FaultTUN:
		threshold = 3
	}
	if threshold > 1 {
		c.faultCount = min(c.faultCount+1, threshold)
		if c.faultCount < threshold {
			return false
		}
	}
	if c.manual || c.budget.Attempts >= mihomoRecoveryMaxAttempts {
		c.status.State = mihomoRecoveryFailed
		if c.status.Error == "" {
			c.status.Error = "gateway service remained unhealthy after restart"
		}
		return false
	}
	if c.now().Before(c.budget.RetryAfter) {
		return false
	}
	if c.checkLocal != nil && !c.reserveNetworkRepair(reason) {
		return false
	}
	c.budget.Attempts++
	c.budget.RetryAfter = time.Time{}
	if !c.saveBudgetLocked(c.budget) {
		return false
	}
	c.operationActive = true
	c.faultCount = 0
	c.status = MihomoRecoveryStatus{State: mihomoRecoveryRecovering, Reason: reason}
	return true
}

func (c *mihomoRecoveryController) beginManual(startedAt time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !startedAt.Equal(c.budget.RuntimeStartedAt) {
		c.resetLocked(startedAt)
	}
	c.manual = true
	c.operationActive = true
	c.faultCount = 0
	c.healthyCount = 0
	c.status.State = mihomoRecoveryRecovering
	c.status.Error = ""
}

func (c *mihomoRecoveryController) finish(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.operationActive = false
	if !c.manual && c.budget.Attempts < mihomoRecoveryMaxAttempts {
		c.budget.RetryAfter = c.now().Add(recoveryCooldown(c.budget.Attempts))
		if !c.saveBudgetLocked(c.budget) {
			return
		}
	}
	// A successful command still needs two fresh healthy observations.
	c.status.State = mihomoRecoveryRecovering
	if err != nil {
		c.status.Error = err.Error()
		if c.manual || c.budget.Attempts >= mihomoRecoveryMaxAttempts {
			c.status.State = mihomoRecoveryFailed
		}
	}
}

func (s *Server) monitorMihomoRecovery(ctx context.Context) {
	var previous MihomoRecoveryStatus
	check := func() {
		s.evaluateMihomoRecovery(ctx)
		if s.bark != nil {
			current := s.mihomoRecovery.snapshot()
			s.bark.recoveryResult(previous, current)
			previous = current
		}
	}
	check()
	ticker := time.NewTicker(autoMihomoRecoveryInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			check()
		}
	}
}

func (s *Server) evaluateMihomoRecovery(ctx context.Context) {
	cfg, err := config.LoadRuntime(s.configPath)
	if err != nil {
		s.mihomoRecovery.observeUnknown()
		return
	}
	if busy, err := gateway.LifecycleOperationInProgress(cfg); err != nil || busy {
		s.mihomoRecovery.observeUnknown()
		return
	}
	activity := s.gatewayActivity.snapshot()
	status, err := s.gatewayStatus(ctx, cfg)
	if err != nil || (status.RuntimeState != "active" && status.RuntimeState != "none") {
		s.mihomoRecovery.observeUnknown()
		return
	}
	reason := mihomoFailureReason(status)
	controller := s.mihomoRecovery
	if controller.checkLocal != nil && cfg.Gateway.Mode == config.GatewayModeSameLAN && !cfg.DHCP.Enabled && status.RuntimeState == "active" && !status.StopRequested {
		if running, exists, readErr := s.store.GatewayDesired(); readErr != nil || (exists && !running) {
			controller.observeUnknown()
			controller.setLocal("paused")
			return
		}
		if reason == "" && status.MihomoError == "" && status.TUNError == "" {
			reason, err = controller.checkLocal(ctx, cfg, status)
			if err != nil || ctx.Err() != nil {
				controller.observeUnknown()
				return
			}
		}
	}
	// Keep slow status probes outside the local lifecycle lock so users can
	// stop during a probe. Discard a sample that overlapped a lifecycle action.
	if !s.lifecycleMu.TryLock() {
		s.mihomoRecovery.observeUnknown()
		return
	}
	handedOff := false
	defer func() {
		if !handedOff {
			s.lifecycleMu.Unlock()
		}
	}()
	if ctx.Err() != nil || activity.known || s.gatewayActivity.snapshot().generation != activity.generation {
		s.mihomoRecovery.observeUnknown()
		return
	}
	if busy, err := gateway.LifecycleOperationInProgress(cfg); err != nil || busy {
		s.mihomoRecovery.observeUnknown()
		return
	}
	if !s.mihomoRecovery.observeRuntime(status) {
		controller.setLocal("paused")
		return
	}
	recovery, err := s.store.Recovery()
	if err != nil || !mihomoRecoveryStageAllowed(cfg.Gateway.Mode, recovery.Stage) {
		s.mihomoRecovery.observeUnknown()
		return
	}
	if reason == "" {
		// A live process alone does not confirm recovery. A failed probe or a
		// disabled TUN must neither trigger restarts nor replenish the budget.
		if status.MihomoError != "" || status.TUNError != "" || (cfg.Transparent.TUNEnabled() && status.TUN != "ready") {
			s.mihomoRecovery.observeUnknown()
			return
		}
		controller.setLocal("healthy")
		s.mihomoRecovery.observeHealthy()
		return
	}
	controller.setLocal(reason)
	if !s.mihomoRecovery.beginIfDue(reason) {
		return
	}

	action := "restart-mihomo"
	if reason == gateway.FaultFrontDNS {
		action = "restart-dns"
	}
	op := newOperation("auto-"+action+"-"+randomToken(8), action)
	if err := s.store.CreateOperation(op); err != nil {
		s.mihomoRecovery.finish(err)
		return
	}
	s.gatewayActivity.update(op)
	handedOff = true
	opCtx := gateway.WithExpectedRuntimeStart(context.Background(), status.RuntimeStartedAt)
	if reason == gateway.FaultCoreDNS || reason == gateway.FaultTUN {
		opCtx = gateway.WithNetworkFault(opCtx, reason)
	}
	go s.runOperationLocked(opCtx, op, cfg.Gateway.Mode, recovery, nil, s.mihomoRecovery.finish)
}

func mihomoFailureReason(status gateway.Status) string {
	if !strings.HasPrefix(status.Mihomo, "running") {
		return mihomoFailureProcessMissing
	}
	if connectionRefused(status.MihomoError) || connectionRefused(status.TUNError) {
		return mihomoFailureControllerRefused
	}
	return ""
}

func connectionRefused(value string) bool {
	return strings.Contains(strings.ToLower(value), "connection refused")
}

func mihomoRecoveryStageAllowed(topology, stage string) bool {
	if topology != config.GatewayModeSameWiFiDHCP {
		return true
	}
	return stage == RecoveryGatewayActive || stage == RecoveryClientValidated || stage == RecoveryClientValidationSkipped
}
