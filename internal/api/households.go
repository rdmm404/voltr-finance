package api

import "time"

type Household struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	CreatedAt *time.Time `json:"createdAt,omitempty"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

type ResolveHouseholdQuery struct {
	ID   *int64  `query:"id"`
	Name *string `query:"name"`
}
