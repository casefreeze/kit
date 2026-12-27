package chain

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/internal/fakerpc"
	"github.com/casefreeze/kit/setup"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/xdr"
)

func deploying(t *testing.T) (*Deployer, *fakerpc.World, setup.Request) {
	issuer, one, two, reviewer := keypair.MustRandom(), keypair.MustRandom(), keypair.MustRandom(), keypair.MustRandom()
	world := fakerpc.New(t).Deployment(issuer.Address(), one.Address(), two.Address(), reviewer.Address())
	return NewDeployer(world.URL, issuer), world, setup.Request{
		Code: "FAIR", Officers: []string{one.Address(), two.Address()}, Reviewer: reviewer.Address(),
		EmergencyWindow: time.Hour, Cooldown: 2 * time.Hour, Notice: 3 * time.Hour, AnswerTime: 4 * time.Hour,
		Wasm: []byte("\x00asm\x01"),
	}
}

func TestSetupAgainstTheStandInChain(t *testing.T) {
	deployer, world, req := deploying(t)
	plan, err := setup.Look(ctx, deployer, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Steps) != 5 || len(world.Sent) != 0 {
		t.Fatalf("to do %v, %d sent", plan.Steps, len(world.Sent))
	}
	if err := setup.Apply(ctx, deployer, plan, func(setup.Step) {}); err != nil {
		t.Fatal(err)
	}
	if len(world.Sent) != 5 || world.Admin[plan.Config.Token] != plan.Rules {
		t.Fatalf("%d sent, admin %v", len(world.Sent), world.Admin)
	}
	// Both flags, or tokens could never be taken back.
	if got := world.Flags[deployer.Issuer()]; got != 2|8 {
		t.Errorf("flags %d", got)
	}
	config, err := deployer.Config(ctx, plan.Rules)
	if err != nil || !slices.Equal(config.Officers, slices.Sorted(slices.Values(req.Officers))) || config.Reviewer != req.Reviewer ||
		config.EmergencyWindow != 3600 || config.Cooldown != 7200 || config.Notice != 10800 || config.AnswerTime != 14400 {
		t.Errorf("setup %+v, %v", config, err)
	}
	again, err := setup.Look(ctx, deployer, req)
	if err != nil || len(again.Steps) != 0 || again.Rules != plan.Rules {
		t.Errorf("again: %v, %v", again.Steps, err)
	}
}

func TestEachSetupHasItsOwnAddress(t *testing.T) {
	deployer, _, req := deploying(t)
	config := contract.Config{Token: fakerpc.Token, Officers: req.Officers, Reviewer: req.Reviewer,
		EmergencyWindow: 1, Cooldown: 2, Notice: 3, AnswerTime: 4}
	hash := [32]byte{1}
	first, err := deployer.RulesAddress(hash, config)
	if err != nil {
		t.Fatal(err)
	}
	if same, _ := deployer.RulesAddress(hash, config); same != first {
		t.Error("the same setup gave another address")
	}
	seen := map[string]bool{first: true}
	for name, change := range map[string]func(*contract.Config){
		"token":    func(c *contract.Config) { c.Token = fakerpc.Rules },
		"officers": func(c *contract.Config) { c.Officers = []string{c.Officers[1], c.Officers[0]} },
		"reviewer": func(c *contract.Config) { c.Reviewer = fakerpc.Reviewer },
		"window":   func(c *contract.Config) { c.EmergencyWindow = 9 },
		"cooldown": func(c *contract.Config) { c.Cooldown = 9 },
		"notice":   func(c *contract.Config) { c.Notice = 9 },
		"answer":   func(c *contract.Config) { c.AnswerTime = 9 },
	} {
		changed := config
		change(&changed)
		address, err := deployer.RulesAddress(hash, changed)
		if err != nil || seen[address] {
			t.Errorf("changing the %s: %s, %v", name, address, err)
		}
		seen[address] = true
	}
	if other, _ := deployer.RulesAddress([32]byte{2}, config); seen[other] {
		t.Error("other code gave the same address")
	}
}

// A dishonest server must not get the issuer's signature on anything that was not built here.
func TestTheIssuerSignsOnlyWhatWasBuilt(t *testing.T) {
	transfer := xdr.InvokeContractArgs{
		ContractAddress: *fakerpc.Address(fakerpc.Token).Address, FunctionName: "transfer",
	}
	under := func(f xdr.HostFunction) []xdr.SorobanAuthorizationEntry {
		entry := fakerpc.CreatedBySender(*f.CreateContractV2)
		entry.RootInvocation.SubInvocations = []xdr.SorobanAuthorizedInvocation{fakerpc.BySender(transfer).RootInvocation}
		return []xdr.SorobanAuthorizationEntry{entry}
	}
	for name, approvals := range map[string]func(xdr.HostFunction) []xdr.SorobanAuthorizationEntry{
		"something under it": under,
		"something else": func(xdr.HostFunction) []xdr.SorobanAuthorizationEntry {
			return []xdr.SorobanAuthorizationEntry{fakerpc.BySender(transfer)}
		},
		"another contract": func(f xdr.HostFunction) []xdr.SorobanAuthorizationEntry {
			other := *f.CreateContractV2
			other.ConstructorArgs = nil
			return []xdr.SorobanAuthorizationEntry{fakerpc.CreatedBySender(other)}
		},
		"from someone else": func(xdr.HostFunction) []xdr.SorobanAuthorizationEntry {
			return []xdr.SorobanAuthorizationEntry{fakerpc.ByAddress(transfer, *fakerpc.Address(fakerpc.Officer).Address)}
		},
	} {
		deployer, world, req := deploying(t)
		world.DeployApprovals = approvals
		config := contract.Config{Token: fakerpc.Token, Officers: req.Officers, Reviewer: req.Reviewer,
			EmergencyWindow: 1, Cooldown: 1, Notice: 1, AnswerTime: 1}
		if err := deployer.Deploy(ctx, [32]byte{1}, config); !errors.Is(err, ErrRefusedToSign) || len(world.Sent) != 0 {
			t.Errorf("%s: %v, %d sent", name, err, len(world.Sent))
		}
	}
}

func TestSetAdminIsNotSignedWithExtras(t *testing.T) {
	deployer, world, _ := deploying(t)
	world.Approvals = func(call xdr.InvokeContractArgs) []xdr.SorobanAuthorizationEntry {
		other := call
		other.Args = []xdr.ScVal{fakerpc.Address(fakerpc.Reviewer)}
		return []xdr.SorobanAuthorizationEntry{fakerpc.BySender(other)}
	}
	if err := deployer.SetAdmin(ctx, fakerpc.Token, fakerpc.Rules); !errors.Is(err, ErrRefusedToSign) || len(world.Sent) != 0 {
		t.Errorf("%v, %d sent", err, len(world.Sent))
	}
}

// The asset contract numbers its errors too. They must not be told as the rules contract's.
func TestARefusedSetupStepKeepsTheNetworksWords(t *testing.T) {
	deployer, world, _ := deploying(t)
	world.Call = func(string, string, []xdr.ScVal) (xdr.ScVal, string) {
		return xdr.ScVal{}, "HostError: Error(Contract, #4)"
	}
	err := deployer.SetAdmin(ctx, fakerpc.Token, fakerpc.Rules)
	var asRules contract.Error
	if err == nil || errors.As(err, &asRules) || !strings.Contains(err.Error(), "Error(Contract, #4)") {
		t.Errorf("got %v", err)
	}
}

func TestAFeeAboveTheCapStopsADeployment(t *testing.T) {
	deployer, world, _ := deploying(t)
	world.Fee = maxResourceFee + 1
	if err := deployer.Upload(ctx, []byte("\x00asm\x01")); !errors.Is(err, ErrRefusedToSign) || len(world.Sent) != 0 {
		t.Errorf("%v, %d sent", err, len(world.Sent))
	}
}
