package watch

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/trustline"
)

// fake holds cases numbered from 1. later, when set, replaces a case after its first read.
type fake struct {
	cases  []contract.Case
	later  map[uint64]contract.Case
	states map[string]trustline.State
	read   map[uint64]int
	holds  map[string]*contract.Hold
	failOn string
}

func (f *fake) Held(_ context.Context, holder string) (*contract.Hold, error) {
	return f.holds[holder], f.fail("held")
}

var errRead = errors.New("read failed")

func (f *fake) CaseCount(context.Context) (uint64, error) {
	return uint64(len(f.cases)), f.fail("count")
}

func (f *fake) Case(_ context.Context, id uint64) (contract.Case, error) {
	if f.read == nil {
		f.read = map[uint64]int{}
	}
	f.read[id]++
	if c, ok := f.later[id]; ok && f.read[id] > 1 {
		return c, f.fail("case")
	}
	return f.cases[id-1], f.fail("case")
}

func (f *fake) Trustline(_ context.Context, holder string) (trustline.State, error) {
	return f.states[holder], f.fail("trustline")
}

func (f *fake) LedgerTime(context.Context) (uint64, error) { return 500, f.fail("time") }

func (f *fake) Config(context.Context) (contract.Config, error) {
	return contract.Config{AnswerTime: 100}, f.fail("config")
}

func (f *fake) fail(what string) error {
	if f.failOn == what {
		return errRead
	}
	return nil
}

func ordered(holder string) contract.Case {
	return contract.Case{Holder: holder, Order: &contract.Fingerprint{1}}
}

func closed(holder string) contract.Case {
	c := ordered(holder)
	c.Ending = contract.Released
	return c
}

// A holder whose hold has ended stays stopped until somebody lifts it. One with a case still open is
// the case's business.
func TestScanReportsHoldsThatAreOver(t *testing.T) {
	over, running := &contract.Hold{Until: 500}, &contract.Hold{Until: 501}
	source := &fake{
		cases:  []contract.Case{closed("over"), closed("over"), closed("running"), closed("none"), ordered("open")},
		states: map[string]trustline.State{"open": trustline.Revoked},
		holds:  map[string]*contract.Hold{"over": over, "running": running, "open": over},
	}
	report, err := Scan(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	if want := []HoldOver{{Holder: "over", Until: 500}}; !slices.Equal(report.HoldsOver, want) {
		t.Errorf("got %v", report.HoldsOver)
	}

	source.failOn = "held"
	if _, err := Scan(context.Background(), source); !errors.Is(err, errRead) {
		t.Errorf("a hold that could not be read: %v", err)
	}
}

func TestScanReportsOnlyOpenCasesThatNeedSomeone(t *testing.T) {
	source := &fake{
		cases: []contract.Case{closed("gone"), ordered("quiet"), ordered("free")},
		states: map[string]trustline.State{
			"gone": trustline.Authorized, "quiet": trustline.Revoked, "free": trustline.Authorized,
		},
	}
	report, err := Scan(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	if report.Cases != 3 || report.Open != 2 || len(report.Findings) != 1 {
		t.Fatalf("got %d cases, %d open, %d findings", report.Cases, report.Open, len(report.Findings))
	}
	found := report.Findings[0]
	if found.ID != 3 || found.Case.Holder != "free" || !slices.Equal(found.Warnings, []Warning{Bypassed}) {
		t.Errorf("got case %d of %s: %q", found.ID, found.Case.Holder, found.Warnings)
	}
}

func TestScanRaisesNothingForACaseJustReleased(t *testing.T) {
	for _, state := range []trustline.State{trustline.Authorized, trustline.Missing} {
		source := &fake{
			cases:  []contract.Case{ordered("holder")},
			later:  map[uint64]contract.Case{1: closed("holder")},
			states: map[string]trustline.State{"holder": state},
		}
		report, err := Scan(context.Background(), source)
		if err != nil {
			t.Fatal(err)
		}
		if report.Open != 0 || len(report.Findings) != 0 {
			t.Errorf("state %d: got %d open and %d findings, want none", state, report.Open, len(report.Findings))
		}
	}
}

func TestScanFailsWhenItCannotRead(t *testing.T) {
	for _, what := range []string{"time", "count", "config", "case", "trustline"} {
		t.Run(what, func(t *testing.T) {
			source := &fake{cases: []contract.Case{ordered("holder")}, failOn: what}
			if _, err := Scan(context.Background(), source); !errors.Is(err, errRead) {
				t.Errorf("got %v, want the read failure", err)
			}
		})
	}
}
