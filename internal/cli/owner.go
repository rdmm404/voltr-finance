package cli

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Defaults says whose cash to work with when a command does not.
type Defaults struct {
	UserID       int64   `json:"userId"`
	HouseholdIDs []int64 `json:"householdIds"`
}

// userFlag is embedded in cash commands.
type userFlag struct {
	UserID *int64 `placeholder:"INT-64" help:"User. Default: VOLTR_USER_ID, else defaults.userId in the config file."`
}

// user resolves the flag, then the environment, then the config file.
func (ctx *runContext) user(flag userFlag) (int64, error) {
	return ctx.resolveUserID(flag.UserID, "--user-id")
}

// resolveUserID resolves an explicit user ID flag, then VOLTR_USER_ID, then defaults.userId.
func (ctx *runContext) resolveUserID(explicit *int64, flagName string) (int64, error) {
	id := ctx.defaults.UserID
	switch value := strings.TrimSpace(os.Getenv("VOLTR_USER_ID")); {
	case explicit != nil:
		id = *explicit
	case value != "":
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return 0, NewCLIError(fmt.Sprintf("VOLTR_USER_ID must be a number, got %q", value))
		}
		id = parsed
	}
	if id < 1 {
		return 0, NewCLIError(fmt.Sprintf("no user: pass %s N, set VOLTR_USER_ID, or add \"defaults\": {\"userId\": N} to the config file", flagName))
	}
	return id, nil
}

// householdIDs resolves like user. Having none is valid.
func (ctx *runContext) householdIDs(flag []int64) ([]int64, error) {
	ids := ctx.defaults.HouseholdIDs
	switch value := strings.TrimSpace(os.Getenv("VOLTR_HOUSEHOLD_ID")); {
	case len(flag) > 0:
		ids = flag
	case value != "":
		ids = nil
		for _, part := range strings.Split(value, ",") {
			id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
			if err != nil {
				return nil, NewCLIError(fmt.Sprintf("VOLTR_HOUSEHOLD_ID must be a number or a comma-separated list, got %q", value))
			}
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		if id < 1 {
			return nil, NewCLIError("household ids must be positive")
		}
	}
	return ids, nil
}
