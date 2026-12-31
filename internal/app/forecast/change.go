package forecast

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
)

// Op names what a Change does.
type Op string

// The operations. Each comment lists the fields it takes; [from] is optional.
const (
	OpOpeningChequing    Op = "chequing.opening"       // amount
	OpChequingFloor      Op = "chequing.floor"         // amount
	OpSalary             Op = "salary.annual"          // amount, [from]
	OpRaise              Op = "salary.raise"           // percent, from
	OpClearSalaryChanges Op = "salary.clear_changes"   //
	OpRetirementPercent  Op = "retirement.percent"     // percent
	OpRetirementFrom     Op = "retirement.from"        // month
	OpSecondIncome       Op = "second_income.set"      // amount (annual gross, 0 removes), [from]
	OpCostSet            Op = "cost.set"               // key, amount
	OpCostAdd            Op = "cost.add"               // key, amount (may be negative; stops at zero)
	OpCostRise           Op = "cost.rise"              // key, percent
	OpOneOffSet          Op = "one_off.set"            // key, amount
	OpOneOffAdd          Op = "one_off.add"            // key, amount (may be negative; stops at zero)
	OpOneOffMonth        Op = "one_off.month"          // key, month
	OpGoalTarget         Op = "goal.target"            // key, amount, [from]
	OpGoalAddTarget      Op = "goal.add_target"        // key, amount
	OpGoalRunningCost    Op = "goal.running_cost"      // key, amount
	OpGoalAddRunningCost Op = "goal.add_running_cost"  // key, amount
	OpGoalMonth          Op = "goal.spend_month"       // key, month
	OpGoalWhenFunded     Op = "goal.spend_when_funded" // key
	OpGoalAdvance        Op = "goal.advance"           // key, amount, month
	OpGoalOrder          Op = "goals.order"            // order, [from]
	OpSwapGoals          Op = "goals.swap"             // order (two keys), swapped everywhere
	OpClearPlan          Op = "plan.clear"             //
	OpOffTheTop          Op = "savings.off_the_top"    // percent
	OpBorrowFrom         Op = "savings.borrow_from"    // order (empty stops borrowing)
	OpSavingsTarget      Op = "savings.target"         // amount
	OpRefund             Op = "refund.set"             // key, amount
	OpRoom               Op = "registered.room"        // amount
	OpInflation          Op = "inflation.set"          // percent
	OpOption             Op = "option.set"             // key (option name), enabled
)

// Change is one edit to an Input, in a form that can be stored and sent.
type Change struct {
	Op      Op       `json:"op"`
	Key     string   `json:"key,omitempty"`
	Amount  *Cents   `json:"amount,omitempty"`
	Percent *float64 `json:"percent,omitempty"`
	Month   Month    `json:"month,omitzero"`
	Order   []string `json:"order,omitzero"`
	Enabled *bool    `json:"enabled,omitempty"`
	From    Month    `json:"from,omitzero"`
}

// OperationInfo says which fields an operation takes, named as in JSON.
type OperationInfo struct {
	Op       Op
	Required []string
	Optional []string
}

var operations = []OperationInfo{
	{Op: OpOpeningChequing, Required: []string{"amount"}},
	{Op: OpChequingFloor, Required: []string{"amount"}},
	{Op: OpSalary, Required: []string{"amount"}, Optional: []string{"from"}},
	{Op: OpRaise, Required: []string{"percent", "from"}},
	{Op: OpClearSalaryChanges},
	{Op: OpRetirementPercent, Required: []string{"percent"}},
	{Op: OpRetirementFrom, Required: []string{"month"}},
	{Op: OpSecondIncome, Required: []string{"amount"}, Optional: []string{"from"}},
	{Op: OpCostSet, Required: []string{"key", "amount"}},
	{Op: OpCostAdd, Required: []string{"key", "amount"}},
	{Op: OpCostRise, Required: []string{"key", "percent"}},
	{Op: OpOneOffSet, Required: []string{"key", "amount"}},
	{Op: OpOneOffAdd, Required: []string{"key", "amount"}},
	{Op: OpOneOffMonth, Required: []string{"key", "month"}},
	{Op: OpGoalTarget, Required: []string{"key", "amount"}, Optional: []string{"from"}},
	{Op: OpGoalAddTarget, Required: []string{"key", "amount"}},
	{Op: OpGoalRunningCost, Required: []string{"key", "amount"}},
	{Op: OpGoalAddRunningCost, Required: []string{"key", "amount"}},
	{Op: OpGoalMonth, Required: []string{"key", "month"}},
	{Op: OpGoalWhenFunded, Required: []string{"key"}},
	{Op: OpGoalAdvance, Required: []string{"key", "amount", "month"}},
	{Op: OpGoalOrder, Required: []string{"order"}, Optional: []string{"from"}},
	{Op: OpSwapGoals, Required: []string{"order"}},
	{Op: OpClearPlan},
	{Op: OpOffTheTop, Required: []string{"percent"}},
	{Op: OpBorrowFrom, Required: []string{"order"}},
	{Op: OpSavingsTarget, Required: []string{"amount"}},
	{Op: OpRefund, Required: []string{"key", "amount"}},
	{Op: OpRoom, Required: []string{"amount"}},
	{Op: OpInflation, Required: []string{"percent"}},
	{Op: OpOption, Required: []string{"key", "enabled"}},
}

// Operations lists every operation in declaration order.
func Operations() []OperationInfo {
	out := slices.Clone(operations)
	for i := range out {
		out[i].Required, out[i].Optional = slices.Clone(out[i].Required), slices.Clone(out[i].Optional)
	}
	return out
}

// Validate checks that the change has the fields its operation takes. Whether
// the keys exist is only known when it is applied.
func (c Change) Validate() error {
	i := slices.IndexFunc(operations, func(o OperationInfo) bool { return o.Op == c.Op })
	if i < 0 {
		return apperrors.Validation(fmt.Sprintf("unknown operation %q", c.Op))
	}
	fields := operations[i]
	present := map[string]bool{
		"key": c.Key != "", "amount": c.Amount != nil, "percent": c.Percent != nil, "month": !c.Month.IsZero(),
		"order": c.Order != nil, "enabled": c.Enabled != nil, "from": !c.From.IsZero(),
	}
	for _, name := range fields.Required {
		if !present[name] {
			return apperrors.Validation(fmt.Sprintf("%s needs %s", c.Op, name))
		}
		delete(present, name)
	}
	for _, name := range fields.Optional {
		delete(present, name)
	}
	var extra []string
	for name, set := range present {
		if set {
			extra = append(extra, name)
		}
	}
	if len(extra) > 0 {
		slices.Sort(extra)
		return apperrors.Validation(fmt.Sprintf("%s does not take %s", c.Op, strings.Join(extra, ", ")))
	}
	return nil
}

// ParseChanges reads a JSON array of changes, rejecting unknown fields.
func ParseChanges(data []byte) ([]Change, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var changes []Change
	if err := decoder.Decode(&changes); err != nil {
		return nil, apperrors.Validation("invalid changes: " + err.Error())
	}
	for i, c := range changes {
		if err := c.Validate(); err != nil {
			return nil, numbered(i, c, err)
		}
	}
	return changes, nil
}

func numbered(i int, c Change, err error) error {
	return apperrors.Validation(fmt.Sprintf("change %d (%s): %s", i+1, c.Op, apperrors.MessageOf(err)))
}

// Apply returns a copy of in with the changes made in order. The result has
// been checked as Run would check it.
func Apply(in Input, changes []Change) (Input, error) {
	out := in.Clone()
	for i, c := range changes {
		err := c.Validate()
		if err == nil {
			err = c.apply(&out)
		}
		if err == nil {
			err = validate(out)
		}
		if err != nil {
			return Input{}, numbered(i, c, err)
		}
	}
	return out, nil
}

func (c Change) apply(in *Input) error {
	var amount Cents
	if c.Amount != nil {
		amount = *c.Amount
	}
	var percent float64
	if c.Percent != nil {
		percent = *c.Percent
	}
	unknown := func(kind string) error { return apperrors.Validation(fmt.Sprintf("there is no %s %q", kind, c.Key)) }
	// added is an amount moved by the change, never pushed below zero.
	added := func(to Cents) Cents {
		if to >= 0 && to+amount < 0 {
			return 0
		}
		return to + amount
	}

	switch c.Op {
	case OpOpeningChequing:
		in.OpeningChequing = amount
	case OpChequingFloor:
		in.ChequingFloor = amount
	case OpSalary, OpRaise, OpClearSalaryChanges, OpRetirementPercent, OpRetirementFrom:
		s := in.Salary
		if s == nil {
			return apperrors.Validation(`there is no salary: add one with "voltr-finance plan apply", as a payroll on an income source: {"incomeSources":[{"name":"...","payroll":{"salary":[{"effectiveOn":"YYYY-MM-DD","annual":"..."}]}}]}`)
		}
		switch c.Op {
		case OpSalary:
			if amount <= 0 {
				return apperrors.Validation("salary must be positive")
			}
			if c.From.IsZero() {
				s.Annual = amount
			} else {
				s.Changes = append(s.Changes, SalaryChange{From: c.From, Annual: amount})
			}
		case OpRaise:
			s.Changes = append(s.Changes, SalaryChange{From: c.From, RaisePercent: percent})
		case OpClearSalaryChanges:
			s.Changes = nil
		case OpRetirementPercent:
			if percent < 0 || percent > 100 {
				return apperrors.Validation("percent must be between 0 and 100")
			}
			s.Retirement.Percent = percent
		case OpRetirementFrom:
			s.Retirement.From = c.Month
		}
	case OpSecondIncome:
		if amount < 0 {
			return apperrors.Validation("amount cannot be negative")
		}
		if amount == 0 {
			in.SecondIncome = nil
			return nil
		}
		from := c.From
		if from.IsZero() && in.SecondIncome != nil {
			from = in.SecondIncome.From
		}
		if from.IsZero() {
			from = in.Start
		}
		in.SecondIncome = &SecondIncome{From: from, AnnualGross: amount}
	case OpCostSet, OpCostAdd, OpCostRise:
		i := slices.IndexFunc(in.Costs, func(x RecurringCost) bool { return x.Key == c.Key })
		if i < 0 {
			return unknown("cost")
		}
		cost := &in.Costs[i]
		switch c.Op {
		case OpCostSet:
			cost.Monthly = amount
		case OpCostAdd:
			cost.Monthly = added(cost.Monthly)
		case OpCostRise:
			if cost.Rise == nil {
				return apperrors.Validation(fmt.Sprintf("cost %q has no yearly rise to change", c.Key))
			}
			cost.Rise.Percent = []YearPercent{{FromYear: in.Start.Year, Percent: percent}}
		}
	case OpOneOffSet, OpOneOffAdd, OpOneOffMonth:
		i := slices.IndexFunc(in.OneOffs, func(x OneOff) bool { return x.Key == c.Key })
		if i < 0 {
			return unknown("one-off")
		}
		// A repeating payment is several one-offs under one key.
		for i := range in.OneOffs {
			if in.OneOffs[i].Key != c.Key {
				continue
			}
			switch c.Op {
			case OpOneOffSet:
				in.OneOffs[i].Amount = amount
			case OpOneOffAdd:
				in.OneOffs[i].Amount = added(in.OneOffs[i].Amount)
			case OpOneOffMonth:
				in.OneOffs[i].Month, in.OneOffs[i].After = c.Month, nil
			}
		}
	case OpGoalTarget, OpGoalAddTarget, OpGoalRunningCost, OpGoalAddRunningCost, OpGoalMonth, OpGoalWhenFunded, OpGoalAdvance:
		i := goalIndex(in.Goals, c.Key)
		if i < 0 {
			return unknown("goal")
		}
		g := &in.Goals[i]
		switch c.Op {
		case OpGoalTarget:
			if !c.From.IsZero() {
				in.PlanChanges = append(in.PlanChanges, PlanChange{From: c.From, Targets: map[string]Cents{c.Key: amount}})
				return nil
			}
			g.Target = amount
		case OpGoalAddTarget:
			g.Target = added(g.Target)
			for _, plan := range in.PlanChanges {
				if target, ok := plan.Targets[c.Key]; ok {
					plan.Targets[c.Key] = added(target)
				}
			}
		case OpGoalRunningCost:
			g.MonthlyCost = amount
		case OpGoalAddRunningCost:
			g.MonthlyCost = added(g.MonthlyCost)
		case OpGoalMonth:
			g.Spend, g.Month = InMonth, c.Month
		case OpGoalWhenFunded:
			g.Spend, g.Month = WhenFunded, Month{}
		case OpGoalAdvance:
			if amount < 0 {
				return apperrors.Validation("amount cannot be negative")
			}
			g.Advance = &Advance{Amount: amount, Month: c.Month}
		}
	case OpGoalOrder:
		if err := completeOrder(in.Goals, c.Order); err != nil {
			return err
		}
		if !c.From.IsZero() {
			in.PlanChanges = append(in.PlanChanges, PlanChange{From: c.From, Order: slices.Clone(c.Order)})
			return nil
		}
		slices.SortFunc(in.Goals, func(a, b Goal) int { return slices.Index(c.Order, a.Key) - slices.Index(c.Order, b.Key) })
	case OpSwapGoals:
		if len(c.Order) != 2 || c.Order[0] == c.Order[1] || goalIndex(in.Goals, c.Order[0]) < 0 || goalIndex(in.Goals, c.Order[1]) < 0 {
			return apperrors.Validation("order must name two different goals")
		}
		a, b := goalIndex(in.Goals, c.Order[0]), goalIndex(in.Goals, c.Order[1])
		in.Goals[a], in.Goals[b] = in.Goals[b], in.Goals[a]
		for _, plan := range in.PlanChanges {
			i, j := slices.Index(plan.Order, c.Order[0]), slices.Index(plan.Order, c.Order[1])
			if i >= 0 && j >= 0 {
				plan.Order[i], plan.Order[j] = plan.Order[j], plan.Order[i]
			}
		}
	case OpClearPlan:
		in.PlanChanges = nil
	case OpOffTheTop:
		if percent < 0 || percent > 100 {
			return apperrors.Validation("percent must be between 0 and 100")
		}
		in.Rules.OffTheTopPercent = percent
	case OpBorrowFrom:
		in.Rules.BorrowFrom = slices.Clone(c.Order)
	case OpSavingsTarget:
		if in.SavingsTarget == nil {
			in.SavingsTarget = &SavingsTarget{}
		}
		in.SavingsTarget.Monthly = amount
	case OpRefund:
		i := slices.IndexFunc(in.Refunds, func(x Refund) bool { return x.Key == c.Key })
		if i < 0 {
			return unknown("refund")
		}
		in.Refunds[i].Amount = amount
	case OpRoom:
		if in.Registered == nil {
			return apperrors.Validation("there is no registered account")
		}
		in.Registered.Room = amount
	case OpInflation:
		in.Inflation = []YearPercent{{FromYear: in.Start.Year, Percent: percent}}
	case OpOption:
		flag := in.Options.byName(c.Key)
		if flag == nil {
			return unknown("option")
		}
		*flag = *c.Enabled
	}
	return nil
}

func completeOrder(goals []Goal, order []string) error {
	named := map[string]bool{}
	for _, key := range order {
		if goalIndex(goals, key) >= 0 {
			named[key] = true
		}
	}
	if len(named) != len(goals) || len(order) != len(goals) {
		return apperrors.Validation("order must name every goal once")
	}
	return nil
}
