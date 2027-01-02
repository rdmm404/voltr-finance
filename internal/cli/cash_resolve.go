package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"rdmm404/voltr-finance/internal/api"
)

func parsePositiveID(value string) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	return id, err == nil && id > 0
}

func todayInToronto() string {
	loc, err := time.LoadLocation("America/Toronto")
	if err != nil {
		loc = time.Local
	}
	return time.Now().In(loc).Format(time.DateOnly)
}

func notFoundCLIError(what, name string, known []string) error {
	message := fmt.Sprintf("there is no %s named %q; ", what, name)
	if len(known) == 0 {
		message += "none exist yet, add one first"
	} else {
		message += "use one of: " + strings.Join(known, ", ")
	}
	return NewCLIError(message)
}

func accountFullName(a api.Account) string {
	if a.PocketOf == "" {
		return a.Name
	}
	return a.PocketOf + "/" + a.Name
}

func accountDisplayNames(items []api.AccountStatus) []string {
	known := make([]string, 0, len(items))
	for _, a := range items {
		if a.ClosedOn != "" {
			continue
		}
		display := a.Name
		for _, b := range items {
			if b.ClosedOn == "" && strings.EqualFold(a.Name, b.Name) && !strings.EqualFold(accountFullName(a.Account), accountFullName(b.Account)) {
				display = accountFullName(a.Account)
				break
			}
		}
		known = append(known, display)
	}
	return known
}

func matchAccountID(accounts []api.AccountStatus, raw string) (int64, error) {
	query := strings.TrimSpace(raw)
	if query == "" {
		return 0, NewCLIError("account name or id is required")
	}
	if id, ok := parsePositiveID(query); ok {
		return id, nil
	}
	var open, closed []api.AccountStatus
	for _, a := range accounts {
		if !strings.EqualFold(a.Name, query) && !strings.EqualFold(accountFullName(a.Account), query) {
			continue
		}
		if a.ClosedOn == "" {
			open = append(open, a)
		} else {
			closed = append(closed, a)
		}
	}
	ambiguous := func(items []api.AccountStatus) error {
		seen := map[string]bool{}
		names := make([]string, 0, len(items))
		duplicateFull := false
		for _, item := range items {
			full := accountFullName(item.Account)
			key := strings.ToLower(full)
			if seen[key] {
				duplicateFull = true
			}
			seen[key] = true
			names = append(names, full)
		}
		if duplicateFull {
			withIDs := make([]string, 0, len(items))
			for _, item := range items {
				withIDs = append(withIDs, fmt.Sprintf("%s (id %d)", accountFullName(item.Account), item.ID))
			}
			return NewCLIError("there is more than one " + query + ": pass its numeric id (" + strings.Join(withIDs, ", ") + ")")
		}
		return NewCLIError("there is more than one " + query + ": say " + strings.Join(names, " or "))
	}
	switch {
	case len(open) == 1:
		return open[0].ID, nil
	case len(open) > 1:
		return 0, ambiguous(open)
	case len(closed) == 1:
		return closed[0].ID, nil
	case len(closed) > 1:
		return 0, ambiguous(closed)
	default:
		return 0, notFoundCLIError("account", query, accountDisplayNames(accounts))
	}
}

func (ctx *runContext) resolveAccountID(userID int64, raw string) (int64, error) {
	ids, err := ctx.resolveAccountIDs(userID, []string{raw})
	if err != nil {
		return 0, err
	}
	return ids[0], nil
}

func (ctx *runContext) resolveAccountIDs(userID int64, raws []string) ([]int64, error) {
	ids := make([]int64, len(raws))
	needList := false
	for i, raw := range raws {
		query := strings.TrimSpace(raw)
		if query == "" {
			return nil, NewCLIError("account name or id is required")
		}
		if id, ok := parsePositiveID(query); ok {
			ids[i] = id
		} else {
			needList = true
		}
	}
	if !needList {
		return ids, nil
	}
	accounts, err := ctx.cash.ListAccounts(ctx.Context, userID)
	if err != nil {
		return nil, err
	}
	for i, raw := range raws {
		if ids[i] != 0 {
			continue
		}
		id, err := matchAccountID(accounts, raw)
		if err != nil {
			return nil, err
		}
		ids[i] = id
	}
	return ids, nil
}

func (ctx *runContext) resolveOptionalAccountPair(userID int64, first, second *string) (*int64, *int64, error) {
	var raws []string
	firstIdx, secondIdx := -1, -1
	if first != nil {
		firstIdx = len(raws)
		raws = append(raws, *first)
	}
	if second != nil {
		secondIdx = len(raws)
		raws = append(raws, *second)
	}
	if len(raws) == 0 {
		return nil, nil, nil
	}
	ids, err := ctx.resolveAccountIDs(userID, raws)
	if err != nil {
		return nil, nil, err
	}
	var firstID, secondID *int64
	if firstIdx >= 0 {
		id := ids[firstIdx]
		firstID = &id
	}
	if secondIdx >= 0 {
		id := ids[secondIdx]
		secondID = &id
	}
	return firstID, secondID, nil
}

func matchPaySourceID(sources []api.PaySource, raw string, allowImplicitSingle bool, today string) (int64, error) {
	query := strings.TrimSpace(raw)
	if query != "" {
		if id, ok := parsePositiveID(query); ok {
			return id, nil
		}
	}
	var current []api.PaySource
	known := make([]string, 0, len(sources))
	var openMatches, endedMatches []api.PaySource
	for _, item := range sources {
		if item.EndsOn == "" || item.EndsOn >= today {
			current = append(current, item)
			known = append(known, item.Name)
		}
		if query != "" && strings.EqualFold(item.Name, query) {
			if item.EndsOn == "" {
				openMatches = append(openMatches, item)
			} else {
				endedMatches = append(endedMatches, item)
			}
		}
	}
	if query != "" {
		switch {
		case len(openMatches) == 1:
			return openMatches[0].ID, nil
		case len(openMatches) > 1:
			return 0, NewCLIError(fmt.Sprintf("there is more than one pay source named %q; pass its numeric id", query))
		case len(endedMatches) == 1:
			return endedMatches[0].ID, nil
		case len(endedMatches) > 1:
			return 0, NewCLIError(fmt.Sprintf("there is more than one ended pay source named %q; pass its numeric id", query))
		default:
			return 0, notFoundCLIError("pay source", query, known)
		}
	}
	if !allowImplicitSingle {
		return 0, NewCLIError("pay source name or id is required")
	}
	switch len(current) {
	case 1:
		return current[0].ID, nil
	case 0:
		return 0, NewCLIError("there is no pay source yet, add one first")
	default:
		return 0, NewCLIError("there is more than one pay source, name one of: " + strings.Join(known, ", "))
	}
}

func (ctx *runContext) resolvePaySourceID(userID int64, raw string, allowImplicitSingle bool) (int64, error) {
	query := strings.TrimSpace(raw)
	if query != "" {
		if id, ok := parsePositiveID(query); ok {
			return id, nil
		}
	}
	if query == "" && !allowImplicitSingle {
		return 0, NewCLIError("pay source name or id is required")
	}
	sources, err := ctx.cash.ListPaySources(ctx.Context, userID)
	if err != nil {
		return 0, err
	}
	return matchPaySourceID(sources, query, allowImplicitSingle, todayInToronto())
}

func matchCostID(costs []api.PlannedCost, raw string, today string) (int64, error) {
	query := strings.TrimSpace(raw)
	if query == "" {
		return 0, NewCLIError("planned cost name or id is required")
	}
	if id, ok := parsePositiveID(query); ok {
		return id, nil
	}
	known := make([]string, 0, len(costs))
	var openMatches, endedMatches []api.PlannedCost
	for _, item := range costs {
		if item.EndsOn == "" || item.EndsOn >= today {
			known = append(known, item.Name)
		}
		if strings.EqualFold(item.Name, query) {
			if item.EndsOn == "" {
				openMatches = append(openMatches, item)
			} else {
				endedMatches = append(endedMatches, item)
			}
		}
	}
	switch {
	case len(openMatches) == 1:
		return openMatches[0].ID, nil
	case len(openMatches) > 1:
		return 0, NewCLIError(fmt.Sprintf("there is more than one planned cost named %q; pass its numeric id", query))
	case len(endedMatches) == 1:
		return endedMatches[0].ID, nil
	case len(endedMatches) > 1:
		return 0, NewCLIError(fmt.Sprintf("there is more than one ended planned cost named %q; pass its numeric id", query))
	default:
		return 0, notFoundCLIError("planned cost", query, known)
	}
}

func (ctx *runContext) resolveCostID(userID int64, raw string) (int64, error) {
	query := strings.TrimSpace(raw)
	if query == "" {
		return 0, NewCLIError("planned cost name or id is required")
	}
	if id, ok := parsePositiveID(query); ok {
		return id, nil
	}
	costs, err := ctx.cash.ListPlannedCosts(ctx.Context, userID)
	if err != nil {
		return 0, err
	}
	return matchCostID(costs, query, todayInToronto())
}
