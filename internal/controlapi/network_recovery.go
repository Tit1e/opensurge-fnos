package controlapi

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"
)

func (c *mihomoRecoveryController) setLocal(value string) {
	if c.checkLocal == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.local = value
}

// 单次故障的重试预算在连续两次健康后重置；滚动窗口独立保存，防止间歇性抖动反复重启。
// 在控制器锁内先记账，重启服务或程序异常退出不能绕过限额。
func (c *mihomoRecoveryController) reserveNetworkRepair(reason string) bool {
	path := filepath.Join(c.store.Dir(), "network-restarts.json")
	var times []time.Time
	now := c.now().UTC()
	raw, err := os.ReadFile(path)
	if !errors.Is(err, os.ErrNotExist) && (err != nil || json.Unmarshal(raw, &times) != nil) {
		c.status.State = mihomoRecoveryFailed
		c.status.Error = "network recovery history unavailable"
		return false
	}
	times = slices.DeleteFunc(times, func(at time.Time) bool { return now.Sub(at) >= 30*time.Minute })
	if len(times) >= 3 {
		c.status.State = mihomoRecoveryRecovering
		c.status.Error = "restart rate limited"
		c.budget.RetryAfter = times[0].Add(30 * time.Minute)
		return false
	}
	times = append(times, now)
	data, _ := json.Marshal(times)
	if err := writeAtomic(path, data, 0600); err != nil {
		c.status.State = mihomoRecoveryFailed
		c.status.Error = "cannot reserve network recovery"
		return false
	}
	c.lastAttempt = now
	c.lastReason = reason
	return true
}
