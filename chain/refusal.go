package chain

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/casefreeze/kit/contract"
)

var contractError = regexp.MustCompile(`Error\(Contract, #(\d+)\)`)

// ErrApprovalUsed is the network refusing a signature it has already accepted once.
var ErrApprovalUsed = errors.New("this approval has already been used; prepare a new one")

// refusal turns a failed simulation into an error. The asset contract numbers its errors too, so
// only a failure of a call to the rules contract is read with the rules contract's table.
func (c *Client) refusal(target, function, message string) error {
	first, _, _ := strings.Cut(message, "\n")
	if target == c.rules {
		if match := contractError.FindStringSubmatch(first); match != nil {
			if code, err := strconv.ParseUint(match[1], 10, 32); err == nil {
				return fmt.Errorf("%s: %w", function, contract.Error(code))
			}
		}
	}
	// The only signature kept and sent a second time is a second officer's approval.
	if target == c.rules && strings.Contains(first, "Error(Auth, ExistingValue)") {
		return fmt.Errorf("%s: %w", function, ErrApprovalUsed)
	}
	return fmt.Errorf("%s: %s", function, first)
}
