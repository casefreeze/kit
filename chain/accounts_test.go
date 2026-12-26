package chain

import (
	"slices"
	"strings"
	"testing"

	"github.com/casefreeze/kit/internal/fakerpc"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// spared is a contract whose reviewer keeps a spare key, the account's first key being switched off.
type spared struct {
	officer, reviewer, spare *keypair.Full
	client                   *Client
	server                   *fakerpc.Server
}

func newSpared(t *testing.T) *spared {
	s := &spared{officer: keypair.MustRandom(), reviewer: keypair.MustRandom(), spare: keypair.MustRandom()}
	config := fakerpc.Config()
	config["officers"] = fakerpc.List(fakerpc.Address(s.officer.Address()), fakerpc.Address(fakerpc.Second))
	config["reviewer"] = fakerpc.Address(s.reviewer.Address())
	s.client, s.server = reads(t, map[string]xdr.ScVal{"config": fakerpc.Struct(config), "decide": fakerpc.Void()})
	s.server.Accounts[s.reviewer.Address()] = true
	s.server.Keys[s.reviewer.Address()] = fakerpc.AccountKeys{Others: map[string]uint32{s.spare.Address(): 1}}
	return s
}

func (s *spared) decide(keys ...*keypair.Full) error {
	return s.client.Writer(keys...).Decide(ctx, 1, true, reason)
}

func TestASpareKeyAnswersAnAppeal(t *testing.T) {
	s := newSpared(t)
	if err := s.decide(s.spare); err != nil {
		t.Fatal(err)
	}
	if len(s.server.Sent) != 1 {
		t.Fatalf("%d sent", len(s.server.Sent))
	}
	// It is the reviewer's transaction, signed with the other key. The fake checks the signature.
	tx := s.server.Sent[0]
	if from := tx.SourceAccount().ToAccountId().Address(); from != s.reviewer.Address() {
		t.Errorf("sent from %s, want the reviewer", from)
	}
	public := keypair.MustParseAddress(s.spare.Address()).Hint()
	if got := [4]byte(tx.Signatures()[0].Hint); got != public {
		t.Error("not signed with the spare key")
	}
}

func TestAKeyThatMayNotAnswerAnAppeal(t *testing.T) {
	for _, tt := range []struct {
		name string
		key  func(s *spared) *keypair.Full
		want string
	}{
		{"a stranger's", func(*spared) *keypair.Full { return keypair.MustRandom() }, "does not sign for"},
		{"the first key, switched off", func(s *spared) *keypair.Full { return s.reviewer }, "does not sign for"},
		{"too light on its own", func(s *spared) *keypair.Full {
			s.server.Keys[s.reviewer.Address()] = fakerpc.AccountKeys{Needs: 2, Others: map[string]uint32{s.spare.Address(): 1}}
			return s.spare
		}, "weight 1"},
		{"an officer's", func(s *spared) *keypair.Full {
			s.server.Keys[s.reviewer.Address()] = fakerpc.AccountKeys{Own: 1, Others: map[string]uint32{s.officer.Address(): 1}}
			return s.officer
		}, "officer's key"},
		{"when the reviewer has no account", func(s *spared) *keypair.Full {
			delete(s.server.Accounts, s.reviewer.Address())
			return s.spare
		}, "no account"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSpared(t)
			err := s.decide(tt.key(s))
			if err == nil || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), "only the reviewer") {
				t.Fatalf("got %v, want %q", err, tt.want)
			}
			if len(s.server.Sent) != 0 {
				t.Error("something was sent")
			}
		})
	}
}

func TestAnAccountSaysWhichKeysCount(t *testing.T) {
	s := newSpared(t)
	other := keypair.MustRandom()
	s.server.Keys[s.reviewer.Address()] = fakerpc.AccountKeys{Own: 2, Needs: 2,
		Others: map[string]uint32{s.spare.Address(): 2, other.Address(): 1}}
	state, err := s.client.Account(ctx, s.reviewer.Address())
	if err != nil {
		t.Fatal(err)
	}
	if !state.Exists || state.Needs != 2 || len(state.Keys) != 3 || state.AloneKeys() != 2 ||
		!state.ActsAlone(s.spare.Address()) || state.ActsAlone(other.Address()) {
		t.Errorf("got %+v", state)
	}
	none, err := s.client.Account(ctx, keypair.MustRandom().Address())
	if err != nil || none.Exists || none.AloneKeys() != 0 {
		t.Errorf("an account that is not there: %+v, %v", none, err)
	}
}

// line is the public key a signed line of a change of officers was signed with.
func line(t *testing.T, f RotationFile, address string) string {
	t.Helper()
	for _, approval := range f.approvals {
		from, err := approval.from()
		if err != nil {
			t.Fatal(err)
		}
		if from != address || !approval.Signed() {
			continue
		}
		credentials, err := addressCredentials(&approval.entry)
		if err != nil {
			t.Fatal(err)
		}
		list, _ := credentials.Signature.GetVec()
		fields, _ := (*list)[0].GetMap()
		public, _ := (*fields)[0].Val.GetBytes()
		key, err := strkey.Encode(strkey.VersionByteAccountID, public)
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	return ""
}

func TestASpareKeySignsAChangeOfOfficers(t *testing.T) {
	r := newRotating(t)
	spare := keypair.MustRandom()
	r.server.Keys[r.reviewer.Address()] = fakerpc.AccountKeys{Others: map[string]uint32{spare.Address(): 1}}

	file := r.prepare(t)
	// The key that was switched off is refused at once, not after everyone else has signed.
	if _, err := r.client.SignRotation(ctx, file, r.reviewer); err == nil || !strings.Contains(err.Error(), "does not sign for") {
		t.Fatalf("the switched-off key: %v", err)
	}
	signed := r.signedBy(t, file, r.two, spare, r.joiner)
	if len(waiting(t, signed)) != 0 || line(t, signed, r.reviewer.Address()) != spare.Address() {
		t.Fatal("the spare key did not sign the reviewer's line")
	}
	if err := r.send(t, signed); err != nil {
		t.Fatal(err)
	}
	if len(r.server.Sent) != 1 {
		t.Errorf("%d sent", len(r.server.Sent))
	}
}

func TestOneKeyNeverSignsForTwo(t *testing.T) {
	// A key listed on the reviewer's account still signs only its owner's line.
	r := newRotating(t)
	r.server.Keys[r.reviewer.Address()] = fakerpc.AccountKeys{Own: 1, Others: map[string]uint32{
		r.two.Address(): 1, r.joiner.Address(): 1}}
	signed := r.signedBy(t, r.prepare(t), r.two, r.joiner)
	if !slices.Equal(waiting(t, signed), []string{r.reviewer.Address()}) {
		t.Fatalf("waiting for %v", waiting(t, signed))
	}

	for _, tt := range []struct {
		name string
		set  func(r *rotating, spare *keypair.Full) *keypair.Full
		want string
	}{
		{"an officer who is not asked, as the reviewer", func(r *rotating, _ *keypair.Full) *keypair.Full {
			r.server.Keys[r.reviewer.Address()] = fakerpc.AccountKeys{Own: 1,
				Others: map[string]uint32{r.one.Address(): 1}}
			return r.one
		}, "officer's key"},
		{"a spare kept for two people", func(r *rotating, spare *keypair.Full) *keypair.Full {
			both := fakerpc.AccountKeys{Own: 1, Others: map[string]uint32{spare.Address(): 1}}
			r.server.Keys[r.reviewer.Address()], r.server.Keys[r.joiner.Address()] = both, both
			return spare
		}, "more than one"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRotating(t)
			file := r.prepare(t)
			key := tt.set(r, keypair.MustRandom())
			if _, err := r.client.SignRotation(ctx, file, key); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want %q", err, tt.want)
			}
		})
	}
}
