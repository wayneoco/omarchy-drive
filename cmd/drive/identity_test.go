package main

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"testing"
)

func TestDialogIdentityRoundTrip(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Backup")
	job["identity"] = []uint64{1<<53 + 1, math.MaxUint64}
	f.seed(job)
	before := f.snapshot()
	value, err := request([]string{"state"})
	mustTest(t, err)
	// Model the JS handoff: generic decoding turns JSON numbers into doubles.
	var dialog struct{ Jobs []testObject }
	mustTest(t, json.Unmarshal([]byte(cliJSON(value)), &dialog))
	wire := dialog.Jobs[0]
	checkJSON(t, wire["identity"], []string{"9007199254740993", "18446744073709551615"})
	s, err := readState()
	mustTest(t, err)
	payload := func() string { return cliJSON([]any{wire, []string{}, false}) }
	draft, _, err := s.draft("run", payload())
	mustTest(t, err)
	if !reflect.DeepEqual(draft.Identity, job["identity"]) {
		t.Fatal("identity changed during review")
	}
	if _, err := preview("run", payload()); err == nil {
		t.Fatal("accepted a different filesystem identity at the same path")
	}
	wire["identity"] = []string{"9007199254740992", "18446744073709551615"}
	if _, _, err := s.draft("run", payload()); !errors.Is(err, errStaleMapping) {
		t.Fatal("rounded review not stale", err)
	}
	if f.snapshot() != before {
		t.Fatal("review rewrote the saved mapping")
	}
	// A schedule-only edit must persist numeric uint64s, not dialog strings.
	wire["identity"] = []string{"9007199254740993", "18446744073709551615"}
	f.do("settings", cliJSON([]any{wire, "Backup", 60}))
	saved, err := readState()
	mustTest(t, err)
	if len(saved.Jobs) != 1 || saved.Jobs[0].Minutes != 60 || !reflect.DeepEqual(saved.Jobs[0].Identity, job["identity"]) {
		t.Fatal("settings edit lost the numeric folder identity or schedule")
	}
}

func TestDialogRejectsMalformedIdentity(t *testing.T) {
	f := newDriveFixture(t)
	job := f.job("Backup")
	for _, raw := range []string{`["1"]`, `["1","2","3"]`, `["1",2]`, `[1,"2"]`, `[null,1]`, `["-1","2"]`, `["1.5","2"]`, `["01","2"]`, `["1","18446744073709551616"]`} {
		job["identity"] = json.RawMessage(raw)
		if _, err := decodeMapping([]byte(cliJSON(job)), false); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	job["identity"] = []string{"1", "2"}
	if _, err := decodeMapping([]byte(cliJSON(job)), true); err == nil {
		t.Fatal("dialog-only identity accepted on disk")
	}
}
