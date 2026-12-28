package watch

import (
	"context"
	"fmt"
	"slices"

	"github.com/casefreeze/kit/contract"
	"github.com/casefreeze/kit/trustline"
)

// Source is what a scan has to read. chain.Client is one.
type Source interface {
	Config(ctx context.Context) (contract.Config, error)
	CaseCount(ctx context.Context) (uint64, error)
	Case(ctx context.Context, id uint64) (contract.Case, error)
	Trustline(ctx context.Context, holder string) (trustline.State, error)
	LedgerTime(ctx context.Context) (uint64, error)
}

// Finding is one open case that needs attention.
type Finding struct {
	ID       uint64
	Case     contract.Case
	Warnings []Warning
}

// Report is the result of looking at every case.
type Report struct {
	Cases    uint64
	Open     uint64
	Findings []Finding
}

// Scan looks at every case. Any failed read fails the whole scan, so that an unread case is never
// counted as fine.
func Scan(ctx context.Context, source Source) (Report, error) {
	var report Report
	now, err := source.LedgerTime(ctx)
	if err != nil {
		return Report{}, err
	}
	report.Cases, err = source.CaseCount(ctx)
	if err != nil {
		return Report{}, err
	}
	config, err := source.Config(ctx)
	if err != nil {
		return Report{}, err
	}
	for id := uint64(1); id <= report.Cases; id++ {
		c, warnings, err := Look(ctx, source, id, now, config.AnswerTime)
		if err != nil {
			return Report{}, fmt.Errorf("case %d: %w", id, err)
		}
		if c.Ending != contract.Open {
			continue
		}
		report.Open++
		if len(warnings) > 0 {
			report.Findings = append(report.Findings, Finding{ID: id, Case: c, Warnings: warnings})
		}
	}
	return report, nil
}

// Look reads one case and says what needs attention about it. Scan does this for every case; it is for a
// program that shows closed cases too. now is the ledger time and answerTime is from the rules.
func Look(ctx context.Context, source Source, id, now, answerTime uint64) (contract.Case, []Warning, error) {
	c, err := source.Case(ctx, id)
	if err != nil || c.Ending != contract.Open {
		return c, nil, err
	}
	state, err := source.Trustline(ctx, c.Holder)
	if err != nil {
		return c, nil, err
	}
	warnings := Check(c, state, now, answerTime)
	// The case and the trustline are read one after the other. After a release in
	// between the holder may send, or delete the trustline, so read the case again before raising either alarm.
	if slices.Contains(warnings, Bypassed) || slices.Contains(warnings, NoTrustline) {
		if c, err = source.Case(ctx, id); err != nil || c.Ending != contract.Open {
			return c, nil, err
		}
		warnings = Check(c, state, now, answerTime)
	}
	return c, warnings, nil
}
