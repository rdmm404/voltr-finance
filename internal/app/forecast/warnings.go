package forecast

// warnings lists problems in the order a reader should see them.
func warnings(in Input, r Result) []Warning {
	var out []Warning
	add := func(w Warning) { out = append(out, w) }
	s := r.Summary

	switch {
	case s.LowestChequing < 0:
		add(Warning{Code: WarnChequingNegative, Severity: SeverityProblem, Month: s.LowestChequingMonth, Amount: s.LowestChequing})
	case s.LowestChequing < in.ChequingFloor-100:
		add(Warning{Code: WarnChequingBelowFloor, Severity: SeverityWatch, Month: s.LowestChequingMonth, Amount: s.LowestChequing})
	}
	for i, goal := range in.Goals {
		g := r.Goals[i]
		switch {
		case goal.Spend == Keep:
		case goal.Spend == InMonth && goal.Month.Sub(in.Start) >= in.Months:
			add(Warning{Code: WarnGoalDateBeyondHorizon, Severity: SeverityNote, Goal: g.Key, Month: goal.Month})
		case g.SpentMonth.IsZero():
			add(Warning{Code: WarnGoalNeverFunded, Severity: SeverityProblem, Goal: g.Key, Amount: g.EndBalance})
		case g.Shortfall > 50 && shortfallFromChequing(in, goal):
			add(Warning{Code: WarnGoalSpentShort, Severity: SeverityWatch, Goal: g.Key, Month: g.SpentMonth, Amount: g.Shortfall})
		case g.Shortfall > 50:
			add(Warning{Code: WarnGoalShortAtDate, Severity: SeverityWatch, Goal: g.Key, Month: g.SpentMonth, Amount: g.Shortfall})
		}
	}
	if in.Registered != nil && s.LowestRoom < 0 {
		add(Warning{Code: WarnRoomExceeded, Severity: SeverityProblem, Amount: -s.LowestRoom})
	}
	for i, o := range in.OneOffs {
		placed := r.OneOffs[i]
		if o.Amount <= 0 {
			continue
		}
		if o.Before != "" {
			at := r.Goals[goalIndex(in.Goals, o.Before)].SpentMonth
			if !at.IsZero() && !placed.Month.Before(at) {
				add(Warning{Code: WarnOneOffAfterGoal, Severity: SeverityWatch, Goal: o.Before, OneOff: o.Key, Month: placed.Month, Amount: o.Amount})
			}
		}
		if placed.Month.Sub(in.Start) >= in.Months {
			add(Warning{Code: WarnOneOffBeyondHorizon, Severity: SeverityNote, OneOff: o.Key, Month: placed.Month, Amount: o.Amount})
		}
	}
	for _, key := range in.Rules.BorrowFrom {
		w := Warning{Code: WarnBorrowed, Severity: SeverityNote, Goal: key}
		for _, m := range r.Months {
			amount := m.BorrowedOverflow
			if key != Overflow {
				amount = m.Goals[goalIndex(in.Goals, key)].Borrowed
			}
			if amount > 50 {
				w.Amount += amount
				w.Months = append(w.Months, m.Month)
			}
		}
		if len(w.Months) > 0 {
			add(w)
		}
	}
	for i, goal := range in.Goals {
		if g := r.Goals[i]; g.AdvanceShort > 50 {
			add(Warning{Code: WarnAdvanceShort, Severity: SeverityWatch, Goal: g.Key, Month: goal.Advance.Month, Amount: g.AdvanceShort})
		}
	}
	for i, goal := range in.Goals {
		if g := r.Goals[i]; goal.Spend == Keep && g.EndBalance < g.Target-50 {
			add(Warning{Code: WarnGoalBelowTarget, Severity: SeverityNote, Goal: g.Key, Amount: g.EndBalance})
		}
	}
	return out
}
