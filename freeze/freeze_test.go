package freeze

import (
	"context"
	"errors"
	"testing"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/trustline"
)

// world is a chain, its officers and its issuer in one. A freeze limits the holder and a revoke
// revokes them, as on the network.
type world struct {
	state                       trustline.State
	open                        uint32
	frozen, ordered, revoked    int
	freezeErr, revokeErr        error
	openErr                     error
	stateErrAfterFreeze         error
	stateErrAfterRevoke         error
	revokeDoesNothing, contract bool
	deletedAfterFreeze          bool
	empty, paymentFails         bool
}

var errBroken = errors.New("broken")

func (w *world) Trustline(context.Context, string) (trustline.State, error) {
	if w.frozen+w.ordered > 0 && w.stateErrAfterFreeze != nil {
		return 0, w.stateErrAfterFreeze
	}
	if w.revoked > 0 && w.stateErrAfterRevoke != nil {
		return 0, w.stateErrAfterRevoke
	}
	return w.state, nil
}

func (w *world) OpenCases(context.Context, string) (uint32, error) { return w.open, w.openErr }

func (w *world) Deletable(context.Context, string) (bool, error) { return w.empty && !w.contract, nil }

func (w *world) Freeze(context.Context, string, string, contract.Fingerprint) (uint64, error) {
	if w.freezeErr != nil {
		return 0, w.freezeErr
	}
	w.frozen++
	return w.opened(), nil
}

func (w *world) FreezeWithOrder(context.Context, string, string, string, contract.Fingerprint, contract.Fingerprint, bool) (uint64, error) {
	if w.freezeErr != nil {
		return 0, w.freezeErr
	}
	w.ordered++
	return w.opened(), nil
}

func (w *world) opened() uint64 {
	w.open++
	switch {
	case w.contract:
		w.state = trustline.Revoked
	case w.deletedAfterFreeze:
		w.state = trustline.Missing
	default:
		w.state = trustline.Limited
	}
	return 4
}

func (w *world) FullRevoke(context.Context, string) error {
	if w.revokeErr != nil {
		return w.revokeErr
	}
	w.revoked++
	if !w.revokeDoesNothing {
		w.state = trustline.Revoked
		// The second step puts something on an empty line, unless it cannot.
		w.empty = w.empty && w.paymentFails
	}
	return nil
}

var ctx = context.Background()

func request() Request { return Request{Officer: "one", Holder: "holder"} }

func ordered() Request {
	r := request()
	r.Second, r.Order = "two", &contract.Fingerprint{2}
	return r
}

func TestRunWithTheIssuerKeyIsComplete(t *testing.T) {
	for name, req := range map[string]Request{"emergency": request(), "ordered": ordered()} {
		w := &world{}
		result, err := Run(ctx, w, w, w, req)
		if err != nil || result.Case != 4 || !result.Complete() || w.revoked != 1 {
			t.Errorf("%s: %+v, %v, %d revokes", name, result, err, w.revoked)
		}
		if (w.ordered == 1) != (req.Order != nil) || w.frozen+w.ordered != 1 {
			t.Errorf("%s: %d emergency, %d ordered", name, w.frozen, w.ordered)
		}
	}
}

func TestRunWithoutTheIssuerKeyIsNotComplete(t *testing.T) {
	w := &world{}
	result, err := Run(ctx, w, w, nil, request())
	if err != nil || result.Case != 4 || result.Complete() || result.State != trustline.Limited {
		t.Errorf("%+v, %v", result, err)
	}
}

// A holder can delete an empty trustline between the freeze and the look after it.
func TestADeletedTrustlineIsNotACompleteFreeze(t *testing.T) {
	w := &world{deletedAfterFreeze: true}
	result, err := Run(ctx, w, w, w, request())
	if result.Case != 4 || result.Complete() || !errors.Is(err, ErrTrustlineGone) || w.revoked != 0 {
		t.Errorf("%+v, %v, %d revokes", result, err, w.revoked)
	}
}

func TestAContractHolderNeedsNoSecondStep(t *testing.T) {
	w := &world{contract: true}
	result, err := Run(ctx, w, w, w, request())
	if err != nil || !result.Complete() || w.revoked != 0 {
		t.Errorf("%+v, %v, %d revokes", result, err, w.revoked)
	}
}

func TestMistakesSendNothing(t *testing.T) {
	noSecond, noOrder, court := ordered(), ordered(), request()
	noSecond.Second = ""
	noOrder.Order = nil
	court.Court = true
	for _, tt := range []struct {
		name string
		w    *world
		req  Request
		want error
	}{
		{"an order and no second officer", &world{}, noSecond, nil},
		{"a second officer and no order", &world{}, noOrder, nil},
		{"a court freeze and no order", &world{}, court, nil},
		{"no trustline", &world{state: trustline.Missing}, request(), ErrNoTrustline},
		{"already under a case", &world{open: 1}, request(), ErrAlreadyOpen},
		{"open cases unreadable", &world{openErr: errBroken}, request(), errBroken},
	} {
		result, err := Run(ctx, tt.w, tt.w, tt.w, tt.req)
		if err == nil || (tt.want != nil && !errors.Is(err, tt.want)) {
			t.Errorf("%s: got %v", tt.name, err)
		}
		if result.Case != 0 || tt.w.frozen+tt.w.ordered+tt.w.revoked != 0 {
			t.Errorf("%s: something was sent", tt.name)
		}
	}
}

func TestASecondCaseCanBeAskedFor(t *testing.T) {
	w := &world{open: 1, state: trustline.Revoked}
	req := ordered()
	req.Another = true
	if result, err := Run(ctx, w, w, w, req); err != nil || result.Case != 4 {
		t.Errorf("%+v, %v", result, err)
	}
}

func TestWhatFailedAndWhatWasDone(t *testing.T) {
	for _, tt := range []struct {
		name     string
		w        *world
		wantCase uint64
	}{
		{"the freeze failed", &world{freezeErr: errBroken}, 0},
		{"the revoke failed", &world{revokeErr: errBroken}, 4},
		{"the revoke changed nothing", &world{revokeDoesNothing: true}, 4},
		{"the trustline could not be read afterwards", &world{stateErrAfterFreeze: errBroken}, 4},
	} {
		result, err := Run(ctx, tt.w, tt.w, tt.w, request())
		if err == nil || result.Case != tt.wantCase {
			t.Errorf("%s: case %d, %v", tt.name, result.Case, err)
		}
	}
}

func TestFinish(t *testing.T) {
	for _, tt := range []struct {
		name string
		w    *world
		sent bool
		want error
	}{
		{"an open case, half frozen", &world{open: 1, state: trustline.Limited}, true, nil},
		{"an open case the holder went around", &world{open: 1, state: trustline.Authorized}, true, nil},
		{"already complete", &world{open: 1, state: trustline.Revoked}, false, nil},
		{"the trustline was deleted", &world{open: 1, state: trustline.Missing}, false, ErrTrustlineGone},
		{"no open case", &world{state: trustline.Limited}, false, ErrNoOpenCase},
		{"the revoke failed", &world{open: 1, state: trustline.Limited, revokeErr: errBroken}, false, errBroken},
		{"open cases unreadable", &world{openErr: errBroken}, false, errBroken},
	} {
		sent, err := Finish(ctx, tt.w, tt.w, "holder")
		if sent != tt.sent || !errors.Is(err, tt.want) {
			t.Errorf("%s: sent %v, %v", tt.name, sent, err)
		}
		if !tt.sent && tt.w.revoked != 0 {
			t.Errorf("%s: a revoke was sent", tt.name)
		}
	}
}

func TestAnEmptyLineIsGivenSomethingToHold(t *testing.T) {
	w := &world{empty: true}
	result, err := Run(ctx, w, w, w, request())
	if err != nil || !result.Complete() || w.revoked != 1 || w.empty {
		t.Errorf("%+v, %v, %d revokes", result, err, w.revoked)
	}
}

func TestALineLeftEmptyIsNotComplete(t *testing.T) {
	w := &world{empty: true, paymentFails: true}
	result, err := Run(ctx, w, w, w, request())
	if !errors.Is(err, ErrDeletable) || result.Complete() || !result.Deletable || result.State != trustline.Revoked {
		t.Errorf("%+v, %v", result, err)
	}
	// Without the issuer's key nothing is put on the line, and the result says so.
	w = &world{empty: true}
	result, err = Run(ctx, w, w, nil, request())
	if err != nil || result.Complete() || !result.Deletable {
		t.Errorf("without the issuer's key: %+v, %v", result, err)
	}
}

// A holder revoked some other way can still delete an empty line, so there is still something to send.
func TestFinishSendsAgainForAnEmptyLine(t *testing.T) {
	w := &world{state: trustline.Revoked, open: 1, empty: true}
	sent, err := Finish(ctx, w, w, "holder")
	if !sent || err != nil || w.revoked != 1 {
		t.Errorf("sent %v, %v, %d revokes", sent, err, w.revoked)
	}
	w = &world{state: trustline.Revoked, open: 1}
	if sent, err := Finish(ctx, w, w, "holder"); sent || err != nil || w.revoked != 0 {
		t.Errorf("a line that holds something: sent %v, %v", sent, err)
	}
}

// When the revoke went through and only the look afterwards failed, that is what has to be said.
func TestARevokeThatCouldNotBeReadBackSaysSo(t *testing.T) {
	w := &world{stateErrAfterRevoke: errBroken}
	if _, err := Run(ctx, w, w, w, request()); !errors.Is(err, ErrUnread) || w.revoked != 1 {
		t.Errorf("run: %v, %d revokes", err, w.revoked)
	}
	w = &world{open: 1, state: trustline.Limited, stateErrAfterRevoke: errBroken}
	if _, err := Finish(ctx, w, w, "holder"); !errors.Is(err, ErrUnread) || w.revoked != 1 {
		t.Errorf("finish: %v, %d revokes", err, w.revoked)
	}
}
