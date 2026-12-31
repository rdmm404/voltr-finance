package plan

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"rdmm404/voltr-finance/internal/app/cash"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
)

// catalog is everything a change can name.
type catalog struct {
	data  Data
	costs []cash.PlannedCost
	input forecast.Input
}

type refKind int

const (
	noRef refKind = iota
	goalRef
	oneOffRef
	lineRef
	refundRef
)

func kindOf(op forecast.Op) refKind {
	switch op {
	case forecast.OpGoalTarget, forecast.OpGoalAddTarget, forecast.OpGoalRunningCost, forecast.OpGoalAddRunningCost,
		forecast.OpGoalMonth, forecast.OpGoalWhenFunded, forecast.OpGoalAdvance:
		return goalRef
	case forecast.OpOneOffSet, forecast.OpOneOffAdd, forecast.OpOneOffMonth:
		return oneOffRef
	case forecast.OpCostSet, forecast.OpCostAdd, forecast.OpCostRise:
		return lineRef
	case forecast.OpRefund:
		return refundRef
	}
	return noRef
}

func idIn(key, prefix string) (int64, bool) {
	rest, ok := strings.CutPrefix(key, prefix)
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	return id, err == nil
}

// goalID accepts "goal:<id>" or a name, preferring an unfinished goal.
func (c catalog) goalID(key string) (int64, bool) {
	if id, ok := idIn(key, goalPrefix); ok {
		return id, true
	}
	found, ok := int64(0), false
	for _, g := range c.data.Goals {
		if strings.EqualFold(g.Name, key) && (!ok || g.Status != Done) {
			found, ok = g.ID, true
		}
	}
	return found, ok
}

func (c catalog) line(key string) (string, bool) {
	name := strings.TrimPrefix(key, linePrefix)
	for _, cost := range c.input.Costs {
		if strings.EqualFold(cost.Key, linePrefix+name) || (strings.EqualFold(name, FlexibleKey) && cost.Key == FlexibleKey) {
			return cost.Key, true
		}
	}
	return "", false
}

// resolve turns the names in changes into the ids that are stored.
func (c catalog) resolve(changes []forecast.Change) ([]forecast.Change, error) {
	out := slices.Clone(changes)
	for i := range out {
		change := &out[i]
		unknown := func(what, name string) error {
			return apperrors.Validation(fmt.Sprintf("change %d (%s): there is no %s %q", i+1, change.Op, what, name))
		}
		if err := change.Validate(); err != nil {
			return nil, apperrors.Validation(fmt.Sprintf("change %d: %s", i+1, apperrors.MessageOf(err)))
		}
		switch kindOf(change.Op) {
		case goalRef:
			id, ok := c.goalID(change.Key)
			if !ok {
				return nil, unknown("goal", change.Key)
			}
			change.Key = goalKey(id)
		case oneOffRef:
			if _, ok := idIn(change.Key, costPrefix); ok {
				break
			}
			if _, ok := idIn(change.Key, followPrefix); ok {
				break
			}
			key := ""
			for _, cost := range c.costs {
				if strings.EqualFold(cost.Name, change.Key) && (key == "" || cost.EndsOn == "") {
					key = costKey(cost.ID)
				}
			}
			for _, follow := range c.data.FollowCosts {
				if key == "" && strings.EqualFold(follow.Name, change.Key) {
					key = followKey(follow.ID)
				}
			}
			if key == "" {
				return nil, unknown("planned cost", change.Key)
			}
			change.Key = key
		case lineRef:
			key, ok := c.line(change.Key)
			if !ok {
				return nil, unknown("budget line", change.Key)
			}
			change.Key = key
		case refundRef:
			if _, ok := idIn(change.Key, refundPrefix); ok {
				break
			}
			i := slices.IndexFunc(c.data.Facts.Refunds, func(r Refund) bool { return strings.EqualFold(r.Name, change.Key) })
			if i < 0 {
				return nil, unknown("refund", change.Key)
			}
			change.Key = refundKey(c.data.Facts.Refunds[i].ID)
		}
		if change.Order != nil {
			order := []string{}
			for _, name := range change.Order {
				if name == forecast.Overflow {
					order = append(order, name)
					continue
				}
				id, ok := c.goalID(name)
				if !ok {
					return nil, unknown("goal", name)
				}
				order = append(order, goalKey(id))
			}
			change.Order = order
		}
	}
	return out, nil
}

// stale is the month a change was dated for, if it is before the forecast.
func (c catalog) stale(change forecast.Change) forecast.Month {
	for _, m := range []forecast.Month{change.From, change.Month} {
		if !m.IsZero() && m.Before(c.input.Start) {
			return m
		}
	}
	return forecast.Month{}
}

// prepare fits stored changes to the plan as it is now. A reason means they no
// longer make sense; a change that is merely past is left out with a note.
func (c catalog) prepare(changes []forecast.Change) (kept []forecast.Change, notes []string, broken string) {
	out := []forecast.Change{}
	for _, change := range changes {
		// Either it is real by now, or it is out of date.
		if m := c.stale(change); !m.IsZero() {
			notes = append(notes, fmt.Sprintf("A change (%s, dated %s) is not applied: that is before the forecast starts", change.Op, m))
			continue
		}
		drop := false
		switch kindOf(change.Op) {
		case goalRef:
			id, _ := idIn(change.Key, goalPrefix)
			goal, ok := findGoal(c.data.Goals, id)
			if !ok {
				return nil, nil, "it changes a goal that has been deleted"
			}
			if goal.Status == Done {
				if goal.Private {
					return nil, nil, "it changes a private goal, which is finished"
				}
				return nil, nil, fmt.Sprintf("it changes the goal %q, which is finished", goal.Name)
			}
		case oneOffRef:
			reason := ""
			if drop, reason = c.oneOff(change.Key); reason != "" {
				return nil, nil, reason
			}
		case lineRef:
			key, ok := c.line(change.Key)
			if !ok {
				return nil, nil, fmt.Sprintf("the budget no longer has a line called %q", strings.TrimPrefix(change.Key, linePrefix))
			}
			change.Key = key
		case refundRef:
			id, _ := idIn(change.Key, refundPrefix)
			if !slices.ContainsFunc(c.data.Facts.Refunds, func(r Refund) bool { return r.ID == id }) {
				return nil, nil, "it changes a refund that has been deleted"
			}
		}
		if change.Order != nil {
			order := []string{}
			for _, key := range change.Order {
				if key == forecast.Overflow {
					order = append(order, key)
					continue
				}
				id, _ := idIn(key, goalPrefix)
				goal, ok := findGoal(c.data.Goals, id)
				if !ok {
					return nil, nil, "its goal order names a goal that has been deleted"
				}
				if goal.Status != Done {
					order = append(order, key)
				}
			}
			switch change.Op {
			case forecast.OpGoalOrder:
				// Goals added since keep their places after the ones it ordered.
				for _, g := range c.input.Goals {
					if !slices.Contains(order, g.Key) {
						order = append(order, g.Key)
					}
				}
			case forecast.OpSwapGoals:
				drop = len(order) != 2
			}
			change.Order = order
		}
		if !drop {
			out = append(out, change)
			continue
		}
		// The bracketed key is replaced by the name when the note is shown.
		if change.Op == forecast.OpSwapGoals {
			notes = append(notes, "A swap of goals is not applied: one of them is finished")
		} else {
			notes = append(notes, fmt.Sprintf("A change (%s) to (%s) is not applied: nothing is left to pay in this forecast", change.Op, change.Key))
		}
	}
	return out, notes, ""
}

// oneOff says whether a change to a payment can be dropped, or why it is broken.
func (c catalog) oneOff(key string) (drop bool, reason string) {
	present := slices.ContainsFunc(c.input.OneOffs, func(o forecast.OneOff) bool { return o.Key == key })
	if id, ok := idIn(key, followPrefix); ok {
		if !slices.ContainsFunc(c.data.FollowCosts, func(f FollowCost) bool { return f.ID == id }) {
			return false, "it changes a cost that has been deleted"
		}
		if !present {
			return false, "it changes a cost that follows a finished goal"
		}
		return false, ""
	}
	id, _ := idIn(key, costPrefix)
	i := slices.IndexFunc(c.costs, func(x cash.PlannedCost) bool { return x.ID == id })
	if i < 0 {
		return false, "it changes a planned cost that has been deleted"
	}
	cost := c.costs[i]
	switch {
	case present:
		return false, ""
	case cost.EndsOn != "" && cost.EndsOn < cost.FirstDueOn:
		return false, fmt.Sprintf("it changes %q, which was cancelled", cost.Name)
	}
	// Paid, past, or now inside a budget line: nothing is left to change.
	return true, ""
}
