package general

import (
	"testing"
	"time"
)

func TestAutoRouteStickyAndCooldown(t *testing.T) {
	var r autoRoutes
	now := time.Now()
	if r.pick("a") != "records" {
		t.Fatal("unexpected initial route")
	}
	r.report("a", "records", false, now)
	if r.pick("a") != "records" {
		t.Fatal("rotated after one failure")
	}
	r.report("a", "records", false, now)
	if r.pick("a") != "split" {
		t.Fatal("did not rotate")
	}
	r.report("a", "records", false, now)
	r.report("a", "split", false, now)
	r.report("a", "split", false, now)
	if r.pick("a") != "split" {
		t.Fatal("ignored cooldown")
	}
	r.report("a", "split", false, now.Add(16*time.Second))
	if r.pick("a") != "records+split" {
		t.Fatal("did not try combination")
	}
	r.report("a", "records+split", true, now.Add(17*time.Second))
	r.report("a", "records+split", false, now.Add(40*time.Second))
	if r.pick("a") != "records+split" || r.pick("b") != "records" {
		t.Fatal("success/host isolation lost")
	}
}
