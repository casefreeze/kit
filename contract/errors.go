package contract

import "fmt"

// Error is a refusal by the rules contract. The numbers are those in types.rs.
type Error uint32

const (
	ErrBadSetup Error = iota + 1
	ErrNotAnOfficer
	ErrAlreadyFrozenOutside
	ErrNoSuchCase
	ErrCaseClosed
	ErrSecondOfficerNeeded
	ErrExpired
	ErrNotExpired
	ErrAlreadyConfirmed
	ErrAlreadyAppealed
	ErrNoAppeal
	ErrAlreadyDecided
	ErrTooSoon
	ErrNoOrder
	_ // 15 to 18 belonged to calls the contract no longer has.
	_
	_
	_
	ErrCasesOpen
	ErrAlreadyOpen
	ErrCleared
	ErrAnswerTooLate
	ErrAnswerNotLate
	ErrNotTheIssuer
	ErrNoHold
	ErrNoOpenCase
	ErrHoldsPending
)

var reasons = map[Error]string{
	ErrBadSetup:             "the contract does not accept those values: it needs two or more different officers, none of them the reviewer, and no time limit of zero",
	ErrNotAnOfficer:         "that key is not an officer of this contract",
	ErrAlreadyFrozenOutside: "the holder is already frozen, and not by this contract",
	ErrNoSuchCase:           "there is no case with that number",
	ErrCaseClosed:           "the case is already closed",
	ErrSecondOfficerNeeded:  "this needs a second, different officer",
	ErrExpired:              "the time to attach an order has passed",
	ErrNotExpired:           "the emergency freeze has not run out yet",
	ErrAlreadyConfirmed:     "the case already has an order",
	ErrAlreadyAppealed:      "the holder has already appealed",
	ErrNoAppeal:             "there is no appeal to decide",
	ErrAlreadyDecided:       "the appeal has already been decided",
	ErrTooSoon:              "one officer froze this holder too recently to do it again alone; a second officer with an order can",
	ErrNoOrder:              "the case has no order yet, so the reviewer cannot uphold it",
	ErrCasesOpen:            "cases are still open",
	ErrAlreadyOpen:          "the holder already has an open case that is not from a court",
	ErrCleared:              "the holder's last appeal was accepted or never answered, so for now only a court order can freeze them",
	ErrAnswerTooLate:        "the time to answer the appeal has passed; it can still be accepted, but the freeze cannot be upheld",
	ErrAnswerNotLate:        "no appeal on this case is past its time to be answered",
	ErrNotTheIssuer:         "only the account that issued the token can hold a holder or be given the admin role back",
	ErrNoHold:               "the issuer has no hold on this holder",
	ErrNoOpenCase:           "the holder has no open case, so the issuer's own stop is not undone by anything and needs no hold",
	ErrHoldsPending:         "a hold has not ended yet",
}

func (e Error) Error() string {
	reason, ok := reasons[e]
	if !ok {
		reason = "unknown reason; this kit is older than the contract"
	}
	return fmt.Sprintf("the contract refused: %s (error %d)", reason, uint32(e))
}
