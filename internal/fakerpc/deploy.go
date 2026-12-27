package fakerpc

import (
	"crypto/sha256"

	"github.com/stellar/go-stellar-sdk/network"
	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// World is a chain that remembers what a setup does to it.
type World struct {
	*Server
	// Admin is who each asset contract takes orders from.
	Admin map[string]string
	// Rules holds the constructor arguments of each rules contract.
	Rules  map[string][]xdr.ScVal
	issuer string
}

// Deployment makes the server answer as a chain on which the issuer and these other accounts exist
// and nothing else has been done.
func (s *Server) Deployment(issuer string, others ...string) *World {
	w := &World{Server: s, Admin: map[string]string{}, Rules: map[string][]xdr.ScVal{}, issuer: issuer}
	for _, account := range append([]string{issuer}, others...) {
		s.Accounts[account] = true
	}
	s.Result = Void()
	s.Call = w.call
	s.OnSend = w.apply
	return w
}

func (w *World) call(contract, function string, args []xdr.ScVal) (xdr.ScVal, string) {
	switch function {
	case "admin":
		return Address(w.Admin[contract]), ""
	case "config":
		a, ok := w.Rules[contract]
		if !ok {
			return xdr.ScVal{}, "HostError: Error(Storage, MissingValue)"
		}
		return Struct(map[string]xdr.ScVal{
			"token": a[0], "officers": a[1], "reviewer": a[2],
			"emergency_window": a[3], "cooldown": a[4], "notice": a[5], "answer_time": a[6],
		}), ""
	}
	return Void(), ""
}

// ContractID is the address a transaction of the given kind creates.
func ContractID(preimage xdr.ContractIdPreimage) string {
	raw, err := xdr.HashIdPreimage{
		Type: xdr.EnvelopeTypeEnvelopeTypeContractId,
		ContractId: &xdr.HashIdPreimageContractId{
			NetworkId:          xdr.Hash(network.ID(network.TestNetworkPassphrase)),
			ContractIdPreimage: preimage,
		},
	}.MarshalBinary()
	if err != nil {
		panic(err)
	}
	id := sha256.Sum256(raw)
	return strkey.MustEncode(strkey.VersionByteContract, id[:])
}

func (w *World) apply(op xdr.Operation) {
	if options, ok := op.Body.GetSetOptionsOp(); ok {
		w.Flags[w.issuer] |= uint32(*options.SetFlags)
		return
	}
	function := op.Body.MustInvokeHostFunctionOp().HostFunction
	switch function.Type {
	case xdr.HostFunctionTypeHostFunctionTypeCreateContract:
		id := ContractID(function.CreateContract.ContractIdPreimage)
		w.Contracts[id], w.Admin[id] = true, w.issuer
	case xdr.HostFunctionTypeHostFunctionTypeUploadContractWasm:
		w.Code[sha256.Sum256(*function.Wasm)] = true
	case xdr.HostFunctionTypeHostFunctionTypeCreateContractV2:
		id := ContractID(function.CreateContractV2.ContractIdPreimage)
		w.Contracts[id], w.Rules[id] = true, function.CreateContractV2.ConstructorArgs
	case xdr.HostFunctionTypeHostFunctionTypeInvokeContract:
		call := function.InvokeContract
		if call.FunctionName == "set_admin" {
			token, err := call.ContractAddress.String()
			if err != nil {
				panic(err)
			}
			admin := call.Args[0].MustAddress()
			if w.Admin[token], err = admin.String(); err != nil {
				panic(err)
			}
		}
	}
}
