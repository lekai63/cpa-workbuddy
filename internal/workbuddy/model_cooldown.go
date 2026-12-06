package workbuddy

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// ModelCooldown reports one model-scoped usage cooldown observed on an
// account so the control panel can show when the model becomes usable again.
type ModelCooldown struct {
	// Model is the model identifier exactly as requested (site prefix included).
	Model string `json:"model"`
	// Reason is the upstream refusal code, for example 6004.
	Reason string `json:"reason,omitempty"`
	// ResetAt is the instant the account's usage window for this model reopens.
	ResetAt time.Time `json:"reset_at"`
}

// noteModelCooldown records a refusal for the control panel and returns it
// unchanged so callers can keep propagating the execution failure.
func (s *Service) noteModelCooldown(authIndex, model string, err *Error) *Error {
	s.recordModelCooldown(authIndex, model, err)
	return err
}

// recordModelCooldown remembers a rate-limit refusal carrying a trustworthy
// reset deadline. Credential-scoped failures and refusals without a deadline
// are ignored: the panel reports model availability, not account health, and
// the host keeps its own authoritative cooldown state.
func (s *Service) recordModelCooldown(authIndex, model string, err *Error) {
	if s == nil || err == nil || err.CredentialScoped || strings.TrimSpace(authIndex) == "" || strings.TrimSpace(model) == "" {
		return
	}
	seconds, parseErr := strconv.ParseInt(strings.TrimSpace(err.RetryAfter), 10, 64)
	if parseErr != nil || seconds <= 0 {
		return
	}
	now := time.Now()
	entry := ModelCooldown{
		Model:   strings.TrimSpace(model),
		Reason:  strings.TrimSpace(err.UpstreamCode),
		ResetAt: now.Add(time.Duration(seconds) * time.Second).UTC(),
	}
	s.cooldownMu.Lock()
	defer s.cooldownMu.Unlock()
	if s.cooldowns == nil {
		s.cooldowns = make(map[string]ModelCooldown)
	}
	s.cooldowns[authIndex+"\x00"+entry.Model] = entry
	s.pruneModelCooldownsLocked(now)
}

func (s *Service) pruneModelCooldownsLocked(now time.Time) {
	for key, entry := range s.cooldowns {
		if !entry.ResetAt.After(now) {
			delete(s.cooldowns, key)
		}
	}
}

// modelCooldownsFor returns the account's live model cooldowns matching any
// of the supplied credential identifiers (executor AuthID or host auth index),
// earliest reset first. Expired entries are dropped so the panel never shows
// stale windows.
func (s *Service) modelCooldownsFor(ids ...string) []ModelCooldown {
	now := time.Now()
	s.cooldownMu.Lock()
	defer s.cooldownMu.Unlock()
	s.pruneModelCooldownsLocked(now)
	wanted := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if strings.TrimSpace(id) != "" {
			wanted[id] = struct{}{}
		}
	}
	entries := make([]ModelCooldown, 0)
	for key, entry := range s.cooldowns {
		if owner, _, ok := strings.Cut(key, "\x00"); ok {
			if _, match := wanted[owner]; match {
				entries = append(entries, entry)
			}
		}
	}
	slices.SortStableFunc(entries, func(a, b ModelCooldown) int {
		return a.ResetAt.Compare(b.ResetAt)
	})
	return entries
}
