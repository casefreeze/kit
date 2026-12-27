package chain

import (
	"errors"
	"fmt"
	"math"

	"github.com/casefreeze/kit/contract"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// record reads the named fields of a contract struct. It keeps the first failure, so a decoder can
// read every field and check once.
type record struct {
	name   string
	fields map[string]xdr.ScVal
	err    error
}

func newRecord(name string, v xdr.ScVal) record {
	m, ok := v.GetMap()
	if !ok || m == nil {
		return record{name: name, err: fmt.Errorf("%s: got %s, want a struct", name, v.Type)}
	}
	fields := make(map[string]xdr.ScVal, len(*m))
	for _, entry := range *m {
		if key, ok := entry.Key.GetSym(); ok {
			fields[string(key)] = entry.Val
		}
	}
	return record{name: name, fields: fields}
}

func (r *record) get(field string) (xdr.ScVal, bool) {
	if r.err != nil {
		return xdr.ScVal{}, false
	}
	v, ok := r.fields[field]
	if !ok {
		r.err = fmt.Errorf("%s: field %q is missing", r.name, field)
	}
	return v, ok
}

func (r *record) wrong(field string, v xdr.ScVal, want string) {
	r.err = fmt.Errorf("%s: field %q is %s, want %s", r.name, field, v.Type, want)
}

func (r *record) address(field string) string {
	v, ok := r.get(field)
	if !ok {
		return ""
	}
	s, err := addressString(v)
	if err != nil {
		r.err = fmt.Errorf("%s: field %q: %w", r.name, field, err)
	}
	return s
}

func (r *record) u64(field string) uint64 {
	v, ok := r.get(field)
	if !ok {
		return 0
	}
	n, ok := v.GetU64()
	if !ok {
		r.wrong(field, v, "a u64")
	}
	return uint64(n)
}

func (r *record) u32(field string) uint32 {
	v, ok := r.get(field)
	if !ok {
		return 0
	}
	n, ok := v.GetU32()
	if !ok {
		r.wrong(field, v, "a u32")
	}
	return uint32(n)
}

func (r *record) boolean(field string) bool {
	v, ok := r.get(field)
	if !ok {
		return false
	}
	b, ok := v.GetB()
	if !ok {
		r.wrong(field, v, "a bool")
	}
	return b
}

// amount reads an i128 that is a classic Stellar amount: never negative, and within int64.
func (r *record) amount(field string) int64 {
	v, ok := r.get(field)
	if !ok {
		return 0
	}
	n, ok := amountOf(v)
	if !ok {
		r.wrong(field, v, "an amount")
	}
	return n
}

// amountOf is an i128 that is a classic Stellar amount.
func amountOf(v xdr.ScVal) (int64, bool) {
	parts, ok := v.GetI128()
	if !ok || parts.Hi != 0 || uint64(parts.Lo) > math.MaxInt64 {
		return 0, false
	}
	return int64(parts.Lo), true
}

// amountVal is the i128 of an amount that is not negative.
func amountVal(n int64) xdr.ScVal {
	return xdr.ScVal{Type: xdr.ScValTypeScvI128, I128: &xdr.Int128Parts{Lo: xdr.Uint64(n)}}
}

func (r *record) fingerprint(field string) contract.Fingerprint {
	var f contract.Fingerprint
	v, ok := r.get(field)
	if !ok {
		return f
	}
	b, ok := v.GetBytes()
	if !ok || len(b) != len(f) {
		r.wrong(field, v, "32 bytes")
		return f
	}
	copy(f[:], b)
	return f
}

// optional reads a fingerprint that may not be there yet. Rust's None arrives as void.
func (r *record) optional(field string) *contract.Fingerprint {
	v, ok := r.get(field)
	if !ok || v.Type == xdr.ScValTypeScvVoid {
		return nil
	}
	f := r.fingerprint(field)
	return &f
}

func (r *record) addresses(field string) []string {
	v, ok := r.get(field)
	if !ok {
		return nil
	}
	list, ok := v.GetVec()
	if !ok || list == nil {
		r.wrong(field, v, "a list")
		return nil
	}
	out := make([]string, 0, len(*list))
	for _, item := range *list {
		s, err := addressString(item)
		if err != nil {
			r.err = fmt.Errorf("%s: field %q: %w", r.name, field, err)
			return nil
		}
		out = append(out, s)
	}
	return out
}

func decodeConfig(v xdr.ScVal) (contract.Config, error) {
	r := newRecord("config", v)
	config := contract.Config{
		Token:           r.address("token"),
		Officers:        r.addresses("officers"),
		Reviewer:        r.address("reviewer"),
		EmergencyWindow: r.u64("emergency_window"),
		Cooldown:        r.u64("cooldown"),
		Notice:          r.u64("notice"),
		AnswerTime:      r.u64("answer_time"),
	}
	if r.err != nil {
		return contract.Config{}, r.err
	}
	return config, nil
}

func decodeCase(v xdr.ScVal) (contract.Case, error) {
	r := newRecord("case", v)
	c := contract.Case{
		Holder:     r.address("holder"),
		OpenedBy:   r.address("opened_by"),
		Reason:     r.fingerprint("reason"),
		Order:      r.optional("order"),
		Court:      r.boolean("court"),
		OrderedAt:  r.u64("ordered_at"),
		Taken:      r.amount("taken"),
		ExpiresAt:  r.u64("expires_at"),
		Appeal:     r.optional("appeal"),
		Decision:   r.optional("decision"),
		Ending:     contract.Ending(r.u32("ending")),
		OpenedAt:   r.u64("opened_at"),
		AppealedAt: r.u64("appealed_at"),
		ClosedAt:   r.u64("closed_at"),
	}
	if r.err == nil && c.Ending > contract.Unanswered {
		r.err = fmt.Errorf("case: unknown ending %d; this kit is older than the contract", c.Ending)
	}
	if r.err != nil {
		return contract.Case{}, r.err
	}
	return c, nil
}

func addressString(v xdr.ScVal) (string, error) {
	a, ok := v.GetAddress()
	if !ok {
		return "", fmt.Errorf("got %s, want an address", v.Type)
	}
	return a.String()
}

func addressVal(address string) (xdr.ScVal, error) {
	var sc xdr.ScAddress
	switch {
	case strkey.IsValidContractAddress(address):
		raw, err := strkey.Decode(strkey.VersionByteContract, address)
		if err != nil {
			return xdr.ScVal{}, err
		}
		var id xdr.ContractId
		copy(id[:], raw)
		sc = xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeContract, ContractId: &id}
	case strkey.IsValidEd25519PublicKey(address):
		id, err := xdr.AddressToAccountId(address)
		if err != nil {
			return xdr.ScVal{}, err
		}
		sc = xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeAccount, AccountId: &id}
	default:
		return xdr.ScVal{}, errors.New("must be an account (G...) or contract (C...) address")
	}
	return xdr.ScVal{Type: xdr.ScValTypeScvAddress, Address: &sc}, nil
}

func bytesVal(b []byte) xdr.ScVal {
	v := xdr.ScBytes(b)
	return xdr.ScVal{Type: xdr.ScValTypeScvBytes, Bytes: &v}
}

func boolVal(b bool) xdr.ScVal {
	return xdr.ScVal{Type: xdr.ScValTypeScvBool, B: &b}
}

// keyBytes is the 32 bytes of an account's public key.
func keyBytes(key *keypair.Full) []byte {
	return strkey.MustDecode(strkey.VersionByteAccountID, key.Address())
}

func u64Val(n uint64) xdr.ScVal {
	v := xdr.Uint64(n)
	return xdr.ScVal{Type: xdr.ScValTypeScvU64, U64: &v}
}
