package controlapi

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// 只存对照结果，不存探测正文、请求头、凭据或用户连接。历史不用于重建连续达标次数。
type decisionCandidate struct {
	Name     string   `json:"name"`
	Provider string   `json:"provider"`
	MS       int64    `json:"ms"`
	Streak   int      `json:"streak"`
	Reasons  []string `json:"reasons"`
}
type selectionDecision struct {
	At         int64                `json:"at"`
	Target     string               `json:"target"`
	Current    string               `json:"current"`
	Baseline   int64                `json:"baseline"`
	Fallback   string               `json:"fallback,omitempty"`
	Result     string               `json:"result"`
	Candidates []*decisionCandidate `json:"candidates"`
}

func (d *selectionDecision) candidate(name, provider string) *decisionCandidate {
	x := &decisionCandidate{Name: name, Provider: provider}
	d.Candidates = append(d.Candidates, x)
	return x
}
func (x *decisionCandidate) explain(base int64, pass bool, streak int) {
	if base > 0 && base < 800 {
		x.Reasons = append(x.Reasons, "fast")
	}
	if base > 0 && x.MS > 0 && x.MS*10 > base*6 {
		x.Reasons = append(x.Reasons, "gain")
	}
	if len(x.Reasons) == 0 {
		x.Streak = min(3, streak)
		if !pass {
			x.Reasons = append(x.Reasons, "streak")
		}
	}
}

type decisionBook struct {
	mu              sync.Mutex
	path            string
	groups          map[string][]selectionDecision
	invalid, failed bool
}

func newDecisionBook(dir string) *decisionBook {
	b := &decisionBook{path: filepath.Join(dir, "selection-decisions.json")}
	err := readJSON(b.path, &b.groups)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		b.invalid = true
		b.groups = nil
	}
	if b.groups == nil {
		b.groups = map[string][]selectionDecision{}
	}
	return b
}
func (b *decisionBook) log(group string, d *selectionDecision) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if d.Result == "" {
		d.Result = "keep"
		if len(d.Candidates) == 0 {
			d.Result = "none"
		}
	}
	rows := append([]selectionDecision{*d}, b.groups[group]...)
	b.groups[group] = rows[:min(len(rows), 144)]
	for k, list := range b.groups {
		b.groups[k] = slices.DeleteFunc(list, func(x selectionDecision) bool { return time.Now().Unix()-x.At >= 86400 })
	}
	if b.invalid {
		return
	}
	data, err := json.Marshal(b.groups)
	b.failed = err != nil || writeAtomic(b.path, data, 0600) != nil
}
func (b *decisionBook) history(group string) []selectionDecision {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now().Unix()
	return slices.DeleteFunc(slices.Clone(b.groups[group]), func(d selectionDecision) bool { return now-d.At >= 86400 })
}
func (b *decisionBook) fault() bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.invalid || b.failed
}
