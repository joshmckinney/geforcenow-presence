package dbussvc

import (
	"encoding/json"
	"testing"
)

func TestGFNServiceMethods(t *testing.T) {
	overrideCh := make(chan string, 4)
	paused := false

	svc := &GFNService{
		overrideChan: overrideCh,
		handlers: Handlers{
			GetStatus: func() Status {
				return Status{
					State:  "playing",
					Game:   "Neon Horizon 2099",
					Paused: paused,
				}
			},
			SetPaused: func(p bool) {
				paused = p
			},
			TogglePause: func() bool {
				paused = !paused
				return paused
			},
		},
	}

	if derr := svc.ForceGame("Cinder II"); derr != nil {
		t.Fatalf("ForceGame error: %v", derr)
	}
	if got := <-overrideCh; got != "Cinder II" {
		t.Errorf("overrideChan = %q, want Cinder II", got)
	}

	if derr := svc.ClearOverride(); derr != nil {
		t.Fatalf("ClearOverride error: %v", derr)
	}
	if got := <-overrideCh; got != "" {
		t.Errorf("overrideChan = %q, want empty", got)
	}

	if derr := svc.SetPaused(true); derr != nil {
		t.Fatalf("SetPaused error: %v", derr)
	}
	if !paused {
		t.Fatal("expected paused=true after SetPaused(true)")
	}

	raw, derr := svc.GetStatus()
	if derr != nil {
		t.Fatalf("GetStatus error: %v", derr)
	}
	var st Status
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		t.Fatalf("unmarshal status JSON: %v", err)
	}
	if st.State != "playing" || st.Game != "Neon Horizon 2099" || !st.Paused {
		t.Errorf("unexpected status: %+v", st)
	}

	next, derr := svc.TogglePause()
	if derr != nil {
		t.Fatalf("TogglePause error: %v", derr)
	}
	if next || paused {
		t.Errorf("expected TogglePause to resume (false), got next=%v paused=%v", next, paused)
	}
}
