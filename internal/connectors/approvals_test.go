package connectors

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func req(caller, digest string) ApprovalRequest {
	return ApprovalRequest{Alias: "jira", Tool: "jira__add", Caller: caller, Bridge: "b-" + caller, Summary: `{"a":1}`, Digest: digest, Full: map[string]any{"a": 1}}
}

// startRequest bir isteği arka planda başlatır ve bekleyen onayın görünmesini bekler.
func startRequest(t *testing.T, a *Approvals, ctx context.Context, r ApprovalRequest) (chan error, string) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- a.Request(ctx, r) }()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, p := range a.Pending("", true) {
			if p.Caller == r.Caller && p.ArgsDigest == r.Digest {
				return done, p.ID
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("bekleyen onay oluşmadı")
	return nil, ""
}

func TestApprovalsApproveDenyExpireCancelAndShutdown(t *testing.T) {
	var changes []string
	var mu sync.Mutex
	a := NewApprovals(300*time.Millisecond, func(ap Approval) {
		mu.Lock()
		changes = append(changes, ap.Status)
		mu.Unlock()
	})
	ctx := context.Background()
	done, id := startRequest(t, a, ctx, req("ajan:A", "d1"))
	if got := a.Pending("b-yok", false); len(got) != 0 {
		t.Error("başka köprü görmemeli")
	}
	if got := a.Pending("", false); len(got) != 0 {
		t.Error("köprü kimliği yoksa hiçbiri görünmemeli")
	}
	if got := a.Pending("b-ajan:A", false); len(got) != 1 {
		t.Error("kendi köprüsü görmeli")
	}
	if _, err := a.Resolve(id, true, "yanlış-özet"); !errors.Is(err, ErrDigestMismatch) {
		t.Fatalf("özet uyuşmazlığı: %v", err)
	}
	if len(a.Pending("", true)) != 1 {
		t.Fatal("uyuşmazlıkta onay beklemeye devam etmeli")
	}
	if _, err := a.Resolve(id, true, "d1"); err != nil || <-done != nil {
		t.Fatal("onay çağrıyı serbest bırakmalı")
	}
	done, id = startRequest(t, a, ctx, req("ajan:A", "d2"))
	if _, err := a.Resolve(id, false, ""); err != nil { // ret özet istemez
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, ErrDenied) {
		t.Errorf("%v", err)
	}
	if _, err := a.Resolve(id, true, "d2"); !errors.Is(err, ErrNoApproval) {
		t.Errorf("çözülmüş onay yeniden çözülemez: %v", err)
	}
	if err := a.Request(ctx, req("ajan:A", "d3")); !errors.Is(err, ErrApprovalTimeout) {
		t.Errorf("süre dolmalı: %v", err)
	}
	if len(a.Pending("", true)) != 0 {
		t.Error("süresi dolan bekleyenlerden düşmeli")
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancelled := make(chan error, 1)
	go func() { cancelled <- a.Request(cancelCtx, req("ajan:A", "d4")) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	if err := <-cancelled; !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
	if len(a.Pending("", true)) != 0 {
		t.Error("tek bekleyen ayrılınca onay iptal edilmeli")
	}
	done, _ = startRequest(t, a, ctx, req("ajan:A", "d5"))
	a.Shutdown()
	if err := <-done; !errors.Is(err, ErrApprovalUnavailable) {
		t.Errorf("kapanışta unavailable: %v", err)
	}
	if err := a.Request(ctx, req("ajan:A", "d6")); !errors.Is(err, ErrApprovalUnavailable) {
		t.Errorf("kapandıktan sonra yeni onay açılmaz: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(changes) < 6 {
		t.Errorf("her oluşma ve çözülme bildirilmeli: %v", changes)
	}
}

func TestIdenticalRequestsGetSeparateApprovalsAndOneApprovalAuthorisesOneCall(t *testing.T) {
	a := NewApprovals(5*time.Second, nil)
	defer a.Shutdown()
	ctx := context.Background()
	first := make(chan error, 1)
	second := make(chan error, 1)
	go func() { first <- a.Request(ctx, req("ajan:A", "ayni")) }()
	go func() { second <- a.Request(ctx, req("ajan:A", "ayni")) }()
	waitPendingCount(t, a, 2)
	pending := a.Pending("", true)
	if pending[0].ID == pending[1].ID {
		t.Fatal("özdeş istekler ayrı onay almalı")
	}
	if _, err := a.Resolve(pending[0].ID, true, "ayni"); err != nil {
		t.Fatal(err)
	}
	// Onaylanan tam bir isteği serbest bırakır; öteki beklemeye devam eder.
	var released, waiting chan error
	select {
	case err := <-first:
		released, waiting = first, second
		if err != nil {
			t.Fatal(err)
		}
	case err := <-second:
		released, waiting = second, first
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("onaylanan istek serbest kalmalı")
	}
	_ = released
	select {
	case err := <-waiting:
		t.Fatalf("öteki istek onay beklemeye devam etmeli: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
	if left := a.Pending("", true); len(left) != 1 || left[0].ID != pending[1].ID {
		t.Fatalf("yalnız ikinci onay bekliyor olmalı: %+v", left)
	}
}

func TestPendingApprovalCapsAreGlobalAndPerBridge(t *testing.T) {
	a := NewApprovals(10*time.Second, nil)
	defer a.Shutdown()
	ctx := context.Background()
	bridged := func(bridge string, i int) ApprovalRequest {
		r := req("ajan:A", fmt.Sprintf("d%d", i))
		r.Bridge = bridge
		return r
	}
	for i := 0; i < MaxPendingApprovalsPerBridge; i++ {
		go func(i int) { _ = a.Request(ctx, bridged("kopru-1", i)) }(i)
	}
	waitPendingCount(t, a, MaxPendingApprovalsPerBridge)
	if err := a.Request(ctx, bridged("kopru-1", 100)); !errors.Is(err, ErrTooManyApprovals) {
		t.Fatalf("köprü başına 10 sınırı: %v", err)
	}
	// Özdeş istek de kendi onayını ister: sınırdayken o da reddedilir.
	if err := a.Request(ctx, bridged("kopru-1", 0)); !errors.Is(err, ErrTooManyApprovals) {
		t.Fatalf("özdeş istek yeni onay ister ve sınırda reddedilir: %v", err)
	}
	// Başka köprüler ve köprüsüz çağıranlar (ortak "bilinmeyen" kova, o da 10) açabilir; toplam 50.
	for i := 0; i < MaxPendingApprovalsPerBridge; i++ {
		go func(i int) { _ = a.Request(ctx, bridged("", 200+i)) }(i)
	}
	waitPendingCount(t, a, 2*MaxPendingApprovalsPerBridge)
	if err := a.Request(ctx, bridged("", 999)); !errors.Is(err, ErrTooManyApprovals) {
		t.Fatalf("köprüsüz çağıranların ortak kovası da 10: %v", err)
	}
	for n := 2; n < 5; n++ {
		for i := 0; i < MaxPendingApprovalsPerBridge; i++ {
			go func(n, i int) { _ = a.Request(ctx, bridged(fmt.Sprintf("kopru-%d", n+1), n*100+i)) }(n, i)
		}
	}
	waitPendingCount(t, a, MaxPendingApprovals)
	if err := a.Request(ctx, bridged("kopru-yeni", 1)); !errors.Is(err, ErrTooManyApprovals) {
		t.Fatalf("toplam 50 sınırı: %v", err)
	}
}

func waitPendingCount(t *testing.T, a *Approvals, n int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if len(a.Pending("", true)) == n {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%d bekleyen onay beklendi, var: %d", n, len(a.Pending("", true)))
}

// Onay ile süre dolumu aynı anda olsa bile Resolve nil dönmüşse onay geçerlidir (durum makinesi tek kilit altında).
func TestResolveThatReturnedSuccessIsNeverUndoneByExpiry(t *testing.T) {
	for i := 0; i < 300; i++ {
		a := NewApprovals(2*time.Millisecond, nil)
		done := make(chan error, 1)
		go func() { done <- a.Request(context.Background(), req("ajan:A", "r")) }()
		var id string
		var early error
		earlyDone := false
		for id == "" && !earlyDone {
			if p := a.Pending("", true); len(p) > 0 {
				id = p[0].ID
			} else {
				select {
				case early = <-done: // yük altında süre, biz görmeden dolmuş olabilir
					earlyDone = true
				case <-time.After(50 * time.Microsecond):
				}
			}
		}
		if earlyDone {
			if !errors.Is(early, ErrApprovalTimeout) {
				t.Fatalf("tur %d: beklenmeyen sonuç %v", i, early)
			}
			continue
		}
		time.Sleep(time.Duration(i%4) * 500 * time.Microsecond)
		_, resolveErr := a.Resolve(id, true, "r")
		err := <-done
		switch {
		case resolveErr == nil && err != nil:
			t.Fatalf("tur %d: Resolve başarılı döndü ama çağrı %v ile bitti", i, err)
		case resolveErr != nil && !errors.Is(err, ErrApprovalTimeout):
			t.Fatalf("tur %d: Resolve %v döndü, çağrı %v", i, resolveErr, err)
		}
	}
}
