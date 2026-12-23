package workbuddy

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestQuotaSnapshotFreshBoundaries(t *testing.T) {
	now := time.Now()
	ttl := 5 * time.Minute
	cases := []struct {
		name  string
		snap  *QuotaSnapshot
		ttl   time.Duration
		fresh bool
	}{
		{"fresh", &QuotaSnapshot{FetchedAt: now.Add(-time.Minute)}, ttl, true},
		{"expired", &QuotaSnapshot{FetchedAt: now.Add(-ttl)}, ttl, false},
		{"future", &QuotaSnapshot{FetchedAt: now.Add(time.Minute)}, ttl, false},
		{"zero-time", &QuotaSnapshot{}, ttl, false},
		{"disabled-ttl", &QuotaSnapshot{FetchedAt: now}, 0, false},
		{"nil", nil, ttl, false},
	}
	for _, tc := range cases {
		if got := quotaSnapshotFresh(tc.snap, tc.ttl, now); got != tc.fresh {
			t.Fatalf("%s: fresh=%v, want %v", tc.name, got, tc.fresh)
		}
	}
}

func TestQuotaGuardRefreshesExpiredSnapshotAndRejectsFreshLowSnapshot(t *testing.T) {
	s := New()
	defer s.Close()
	if err := s.UpdateConfig(PluginConfig{
		CNModelPrefix: true, IntlModelPrefix: true, SmartModelAggregation: true, ExcludeAutoModels: true,
		AutoCheckinEnabled: true, AutoCheckinTime: "09:00",
		MinCreditThreshold: 5, QuotaGuardTTLSeconds: 300,
	}); err != nil {
		t.Fatal(err)
	}
	prepared := preparedChat{upstreamModel: "paid-model", catalog: &CatalogModel{ID: "paid-model"}}
	req := executorRequest{AuthID: "workbuddy-low", HostCallbackID: "guard-internal"}

	// Fresh low snapshot rejects without touching host callbacks.
	s.cacheQuota(req.AuthID, QuotaSnapshot{Remaining: 2, FetchedAt: time.Now()})
	called := 0
	call := func(method string, raw []byte) ([]byte, error) {
		called++
		return nil, errors.New("unexpected host callback")
	}
	err := s.enforceCreditGuard(context.Background(), req, call, prepared)
	detail, ok := errors.AsType[*Error](err)
	if !ok || detail.Code != quotaGuardErrorCode || detail.HTTPStatus != 429 || detail.RetryAfter != quotaGuardRetryAfter || called != 0 {
		t.Fatalf("fresh snapshot error=%+v called=%d", detail, called)
	}

	// Expired snapshot triggers a refresh; an unavailable host fails open.
	s.cacheQuota(req.AuthID, QuotaSnapshot{Remaining: 2, FetchedAt: time.Now().Add(-time.Hour)})
	if err := s.enforceCreditGuard(context.Background(), req, call, prepared); err != nil {
		t.Fatalf("expired snapshot fail-open expected, got %v", err)
	}
	if called == 0 {
		t.Fatal("expired snapshot did not attempt a quota refresh")
	}
	if !s.guardRefreshSuppressed(req.AuthID, time.Now()) {
		t.Fatal("failed refresh must enter the quiet window")
	}
}
