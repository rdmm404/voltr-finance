package cash

import (
	"math"
	"slices"
	"strings"
	"testing"
)

// phone is a monthly bill of 55 on card A, due on the 15th from December.
func phone() PlannedCost {
	return PlannedCost{ID: 7, Name: "Phone", Kind: Bill, AmountCents: dollars(55), FirstDueOn: "2026-12-15", Every: &Every{1, Months},
		CategoryID: ptr(health), PaidFromAccountID: ptr(cardAID), CreatedOn: "2026-12-01"}
}

func (w *world) item(t *testing.T, day Date) RecurringItem {
	t.Helper()
	items := Recurring(w.Snapshot, at(day, 23))
	if len(items) != 1 {
		t.Fatalf("items=%+v", items)
	}
	return items[0]
}

func TestRecurringStates(t *testing.T) {
	billed := func(day Date, amount int64, name string) *world {
		w := base()
		w.Costs = []PlannedCost{phone()}
		if amount != 0 {
			w.spend(day, amount, health, nil)
			w.on(cardAID).Description = name
		}
		return w
	}
	for name, tc := range map[string]struct {
		w       *world
		today   Date
		through Date
		want    PaymentState
	}{
		"a week before":                   {billed("", 0, ""), "2026-12-08", "2026-12-08", StateDueSoon},
		"longer before":                   {billed("", 0, ""), "2026-12-07", "2026-12-07", StateUpcoming},
		"two days late is not late yet":   {billed("", 0, ""), "2026-12-17", "2026-12-17", StateDueSoon},
		"three days late":                 {billed("", 0, ""), "2026-12-18", "2026-12-18", StateLate},
		"late, but not logged that far":   {billed("", 0, ""), "2026-12-20", "2026-12-17", StateUnknown},
		"paid by its name":                {billed("2026-12-17", 57, "PHONE CO 1234"), "2026-12-22", "2026-12-22", StatePaid},
		"the name as part of a word":      {billed("2026-12-17", 57, "Headphones"), "2026-12-22", "2026-12-22", StateLate},
		"a charge a quarter larger":       {billed("2026-12-17", 69, "Phone"), "2026-12-22", "2026-12-22", StateLate},
		"a charge six days after":         {billed("2026-12-21", 55, "Phone"), "2026-12-22", "2026-12-22", StateLate},
		"paid, and the next one is close": {billed("2026-12-17", 55, "phone"), "2027-01-09", "2027-01-09", StateDueSoon},
	} {
		tc.w.CompleteThrough = tc.through
		if got := tc.w.item(t, tc.today); got.State != tc.want {
			t.Errorf("%s: %s, want %s (%+v)", name, got.State, tc.want, got)
		}
	}
}

func TestRecurringPaymentIsSeparateFromManualBudgetLine(t *testing.T) {
	w := base()
	w.Costs = []PlannedCost{phone()}
	w.Costs[0].FirstDueOn = "2026-12-24"
	// Phone ($55, category health) is counted directly in plannedCosts,
	// leaving the $100 manual Health line untouched.
	unpaid := w.position("2026-12-23")
	wantOK(t, unpaid, 6290, 4790-55)
	if unpaid.Totals.CostsCents != dollars(55) || unpaid.Costs[0].CoveredByBudgetCents != 0 {
		t.Fatalf("totals=%+v costs=%+v", unpaid.Totals, unpaid.Costs)
	}
	// When Phone charges $60 on card A, it pays the Phone bill and does NOT eat
	// the $100 manual Health line (free to spend only changes by the $5 price delta).
	w.spend("2026-12-23", 60, health, nil)
	w.on(cardAID).Description = "Phone"
	paid := w.position("2026-12-23")
	wantOK(t, paid, 6290-60, 4790-60)
	if got := lineSpent(t, paid, "Health"); got != 0 {
		t.Fatalf("Health manual line spent = %d, want 0", got)
	}
	if !paid.Costs[0].Matched || paid.Costs[0].Status != Paid || paid.Costs[0].PaidOn != "2026-12-23" {
		t.Fatalf("costs=%+v", paid.Costs)
	}
	wantWarning(t, paid, CodePriceChanged)
	w.Costs[0].Varies = true
	wantNoWarning(t, w.position("2026-12-23"), CodePriceChanged)

	// A regular purchase in the same category (health) DOES count against the manual line.
	w.spend("2026-12-23", 40, health, nil)
	w.on(cardAID).Description = "Pharmacy"
	afterManual := w.position("2026-12-23")
	if got := lineSpent(t, afterManual, "Health"); got != 40 {
		t.Fatalf("Health manual line spent = %d, want 40", got)
	}
	wantOK(t, afterManual, 6290-60, 4790-60)
}

func TestAPartnerCanPayAHouseholdBill(t *testing.T) {
	w := base()
	w.Costs = []PlannedCost{phone()}
	w.Costs[0].HouseholdID, w.Costs[0].CategoryID = ptr(household), ptr(food)
	w.spend("2026-12-15", 55, food, ptr(household))
	w.Transactions[len(w.Transactions)-1].AuthorID = 2
	w.Transactions[len(w.Transactions)-1].Description = "Phone"
	if got := w.item(t, "2026-12-22"); got.State != StatePaid {
		t.Fatalf("%+v", got)
	}
	w.settled("2026-12-22").wantBalance(t, cardAID, 500, 0)
}

func TestPriceChangesKeepTheOldMonths(t *testing.T) {
	cost := phone()
	cost.Prices = []Price{{StartsOn: "2027-02-01", AmountCents: dollars(60)}}
	for month, want := range map[Date]int64{"2026-12-01": 55, "2027-01-01": 55, "2027-02-01": 60, "2027-06-01": 60, "2026-11-01": 0} {
		if got, _ := DueIn(cost, month); got != dollars(want) {
			t.Errorf("%s: %d", month, got)
		}
	}
	cost.EndsOn = "2027-03-01"
	if got, _ := DueIn(cost, "2027-03-01"); got != 0 {
		t.Fatalf("after the end: %d", got)
	}
	weekly := phone()
	weekly.Every = &Every{2, Weeks}
	weekly.FirstDueOn = "2027-01-01"
	if got, first := DueIn(weekly, "2027-01-01"); got != dollars(3*55) || first != "2027-01-01" {
		t.Fatalf("three in January: %d from %s", got, first)
	}
}

func TestAChargeAfterTheEndWarns(t *testing.T) {
	w := base()
	w.Costs = []PlannedCost{phone()}
	w.Costs[0].EndsOn = "2026-12-01"
	w.spend("2026-12-21", 55, health, nil)
	w.on(cardAID).Description = "Phone"
	wantWarning(t, w.position("2026-12-22"), CodeChargedAfterEnd)
	// Signed up again under the same name: nothing to say.
	again := phone()
	again.ID, again.FirstDueOn = 8, "2026-12-21"
	w.Costs = append(w.Costs, again)
	wantNoWarning(t, w.position("2026-12-22"), CodeChargedAfterEnd)
}

func TestSavingForRareBills(t *testing.T) {
	insurance := func(created Date) *world {
		w := base()
		w.Costs = []PlannedCost{{ID: 1, Name: "Insurance", Kind: Bill, AmountCents: dollars(600), FirstDueOn: "2027-06-10", Every: &Every{6, Months}, CreatedOn: created}}
		return w
	}
	// December to May hold a sixth each, December's already.
	p := insurance("2026-12-01").position("2026-12-22")
	wantOK(t, p, 6290, 4690)
	if len(p.SavedForBills) != 1 || p.SavedForBills[0].HeldCents != dollars(100) || p.SavedForBills[0].DueOn != "2027-06-10" {
		t.Fatalf("saved=%+v", p.SavedForBills)
	}
	for name, tc := range map[string]struct {
		change func(*PlannedCost, *Settings)
		saved  int64
	}{
		"added earlier than the period":  {func(c *PlannedCost, _ *Settings) { c.CreatedOn = "2026-01-01" }, 100},
		"added with two months to go":    {func(c *PlannedCost, _ *Settings) { c.FirstDueOn = "2027-02-10" }, 300},
		"due next month, all of it":      {func(c *PlannedCost, _ *Settings) { c.FirstDueOn = "2027-01-20" }, 600},
		"due within the horizon":         {func(c *PlannedCost, _ *Settings) { c.FirstDueOn = "2027-01-02" }, 0},
		"switched off":                   {func(c *PlannedCost, _ *Settings) { c.SaveUp = ptr(false) }, 0},
		"rarer than the setting":         {func(_ *PlannedCost, s *Settings) { s.AutoSaveMinIntervalMonths = 7 }, 0},
		"switched on for a rare setting": {func(c *PlannedCost, s *Settings) { s.AutoSaveMinIntervalMonths = 7; c.SaveUp = ptr(true) }, 100},
		"smaller than the setting":       {func(c *PlannedCost, s *Settings) { s.AutoSaveMinCents = dollars(601) }, 0},
		"just large enough":              {func(c *PlannedCost, s *Settings) { s.AutoSaveMinCents = dollars(600) }, 100},
		"small and switched on":          {func(c *PlannedCost, s *Settings) { s.AutoSaveMinCents, c.SaveUp = dollars(601), ptr(true) }, 100},
		"small with a month to start":    {func(c *PlannedCost, s *Settings) { s.AutoSaveMinCents, c.SaveFrom = dollars(601), "2026-12-01" }, 100},
		"monthly and large":              {func(c *PlannedCost, s *Settings) { s.AutoSaveMinCents, c.Every = dollars(1), &Every{1, Months} }, 0},
		"paid from savings":              {func(c *PlannedCost, _ *Settings) { c.PaidFromAccountID = ptr(savingsID) }, 0},
		"monthly":                        {func(c *PlannedCost, _ *Settings) { c.Every = &Every{1, Months} }, 0},
	} {
		w := insurance("2026-12-01")
		tc.change(&w.Costs[0], &w.Settings)
		if got := w.position("2026-12-22").Totals.SavedForBillsCents; got != dollars(tc.saved) {
			t.Errorf("%s: %d, want %d", name, got/100, tc.saved)
		}
	}
	t.Run("due within the horizon it is a planned cost", func(t *testing.T) {
		w := insurance("2026-12-01")
		w.Costs[0].FirstDueOn = "2027-01-02"
		p := w.position("2026-12-22")
		wantOK(t, p, 6290, 4190)
		if !p.SavedForBills[0].Counted {
			t.Fatalf("saved=%+v", p.SavedForBills)
		}
	})
}

func TestAPartnersHouseholdBillDoesNotEatMyManualLineOrMyChequing(t *testing.T) {
	last := func(w *world) int64 { return w.position("2026-12-22").Projection.Days[41].BalanceCents }
	w := base()
	without := last(w)
	partners := PlannedCost{ID: 9, UserID: 2, Name: "Internet", Kind: Bill, AmountCents: dollars(100), FirstDueOn: "2026-12-15", Every: &Every{1, Months},
		CategoryID: ptr(food), HouseholdID: ptr(household)}
	w.SharedCosts = []PlannedCost{partners}
	// A partner's recurring bill is neither in the user's costs nor in their manual line.
	if got := last(w); got != without {
		t.Fatalf("got %d, without %d", got/100, without/100)
	}
	// When the partner pays Internet in the food category, it does not eat the manual Food line.
	w.spend("2026-12-15", 100, food, ptr(household))
	w.Transactions[len(w.Transactions)-1].AuthorID = 2
	w.Transactions[len(w.Transactions)-1].Description = "Internet"
	p := w.position("2026-12-22")
	if len(p.Costs) != 0 {
		t.Fatalf("a partner's bill is not the user's to pay: %+v", p.Costs)
	}
	if got := lineSpent(t, p, "Food"); got != 350 {
		t.Fatalf("Food manual line spent = %d, want 350", got)
	}
}

func TestSuggestions(t *testing.T) {
	w := base()
	w.Transactions = nil
	log := func(name string, amount int64, days ...Date) {
		for _, day := range days {
			w.spend(day, amount, shopping, nil)
			w.on(cardAID).Description = name
		}
	}
	log("STREAMFLIX 8812 OCT", 17, "2026-10-04")
	log("Streamflix 9120 nov", 17, "2026-11-04")
	log("StreamFlix 9931 Dec", 18, "2026-12-04")
	log("Yearly club", 90, "2025-12-10", "2026-12-12")
	// Regular, but no bill: the amounts or the gaps differ.
	for i, day := range []Date{"2026-11-07", "2026-11-14", "2026-11-21", "2026-11-28", "2026-12-05"} {
		log("Corner grocer", int64(40+25*i), day)
	}
	log("Transit reload", 20, "2026-10-01", "2026-10-09", "2026-11-02", "2026-11-05", "2026-12-01")
	log("Stopped gym", 45, "2026-06-01", "2026-07-01", "2026-08-01")
	log("Twice only", 30, "2026-11-01", "2026-12-01")
	log("Phone", 55, "2026-10-15", "2026-11-15", "2026-12-15") // already added
	w.Costs = []PlannedCost{phone()}

	got := Suggest(w.Snapshot, at("2026-12-22", 12))
	var names []string
	for _, s := range got {
		names = append(names, s.Name)
	}
	if !slices.Equal(names, []string{"StreamFlix", "Yearly club"}) {
		t.Fatalf("suggested %q", names)
	}
	if s := got[0]; s.Every != (Every{1, Months}) || !s.Varies || s.AmountCents != dollars(18) || s.NextDueOn != "2027-01-04" || s.Charges != 3 || *s.AccountID != cardAID {
		t.Fatalf("%+v", s)
	}
	if got[1].Every != (Every{1, Years}) {
		t.Fatalf("%+v", got[1])
	}
}

func TestSuggestionsTellFourWeeksFromAMonth(t *testing.T) {
	for name, tc := range map[string]struct {
		days []Date
		want Every
		next Date
	}{
		"every four weeks":         {[]Date{"2026-10-07", "2026-11-04", "2026-12-02"}, Every{4, Weeks}, "2026-12-30"},
		"shipped a day late":       {[]Date{"2026-10-07", "2026-11-04", "2026-12-03"}, Every{4, Weeks}, "2026-12-31"},
		"one never entered":        {[]Date{"2026-08-12", "2026-09-09", "2026-11-04", "2026-12-02"}, Every{4, Weeks}, "2026-12-30"},
		"monthly since a while":    {[]Date{"2026-07-08", "2026-08-05", "2026-09-02", "2026-09-30", "2026-11-01", "2026-12-01"}, Every{1, Months}, "2027-01-01"},
		"monthly over a February":  {[]Date{"2026-01-04", "2026-02-04", "2026-03-04"}, Every{1, Months}, "2026-04-04"},
		"monthly, moved a weekend": {[]Date{"2026-01-06", "2026-02-04", "2026-03-04"}, Every{1, Months}, "2026-04-04"},
		"monthly on the last day":  {[]Date{"2025-12-31", "2026-01-31", "2026-02-28"}, Every{1, Months}, "2026-03-28"},
	} {
		w := base()
		w.Transactions = nil
		for _, day := range tc.days {
			w.spend(day, 80, food, nil)
			w.on(cardAID).Description = "Coffee beans"
		}
		got := Suggest(w.Snapshot, at(tc.days[len(tc.days)-1].AddDays(3), 12))
		if len(got) != 1 || got[0].Every != tc.want || got[0].NextDueOn != tc.next {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// Four weeks apart, most months hold one payment and some hold two.
func TestAMonthCanHoldTwoPayments(t *testing.T) {
	cost := PlannedCost{AmountCents: dollars(80), FirstDueOn: "2026-12-02", Every: &Every{4, Weeks}}
	for month, want := range map[Date]int64{"2026-12-01": 160, "2027-01-01": 80, "2027-02-01": 80} {
		if got, _ := DueIn(cost, month); got != dollars(want) {
			t.Errorf("%s: %s", month, money(got))
		}
	}
}

func TestSuggestionsSurviveMessyRecords(t *testing.T) {
	type charge struct {
		name   string
		amount float64
		on     Date
	}
	for name, tc := range map[string]struct {
		charges []charge
		want    string // name, or nothing
		count   int
	}{
		"a month never entered":    {[]charge{{"Cover Co", 36, "2026-08-01"}, {"Cover Co", 36, "2026-10-01"}, {"Cover Co", 36, "2026-11-01"}, {"Cover Co", 36, "2026-12-01"}}, "Cover Co", 4},
		"mostly never entered":     {[]charge{{"Cover Co", 36, "2026-07-01"}, {"Cover Co", 36, "2026-09-01"}, {"Cover Co", 36, "2026-11-01"}, {"Cover Co", 36, "2026-12-01"}}, "", 0},
		"a name cut short":         {[]charge{{"Square Cover Co", 36, "2026-10-01"}, {"SQUARE COVER CO S", 36, "2026-11-01"}, {"SQUARE COVER CO S", 36, "2026-12-01"}}, "SQUARE COVER CO", 3},
		"entered twice":            {[]charge{{"Box", 4.3, "2026-10-16"}, {"Box", 4.3, "2026-10-16"}, {"Box", 4.4, "2026-11-16"}, {"Box", 4.3, "2026-12-16"}}, "Box", 3},
		"a price long gone":        {[]charge{{"Telco", 88, "2026-08-03"}, {"Telco", 52, "2026-10-03"}, {"Telco", 52, "2026-11-03"}, {"Telco", 52, "2026-12-03"}}, "Telco", 3},
		"a longer name elsewhere":  {[]charge{{"North Shop", 12, "2026-12-02"}, {"North Shop", 90, "2026-12-09"}, {"North Shop Cover", 20, "2026-10-05"}, {"North Shop Cover", 20, "2026-11-05"}, {"North Shop Cover", 20, "2026-12-05"}}, "North Shop Cover", 3},
		"a shop once a week or so": {[]charge{{"Grocer", 80, "2026-11-20"}, {"Grocer", 64, "2026-11-26"}, {"Grocer", 81, "2026-12-04"}, {"Grocer", 78, "2026-12-11"}, {"Grocer", 83, "2026-12-15"}}, "", 0},
		"dinner every other month": {[]charge{{"Diner", 24, "2026-07-20"}, {"Diner", 24.5, "2026-09-20"}, {"Diner", 25, "2026-11-20"}}, "", 0},
		"transit":                  {[]charge{{"Transit", 3.3, "2026-12-01"}, {"Transit", 3.3, "2026-12-02"}, {"Transit", 3.3, "2026-12-04"}, {"Transit", 3.3, "2026-12-15"}}, "", 0},
	} {
		w := base()
		for _, c := range tc.charges {
			w.spend(c.on, 1, fun, nil)
			last := &w.Transactions[len(w.Transactions)-1]
			last.AmountCents, last.Description = int64(math.Round(c.amount*100)), c.name
		}
		got := Suggest(w.Snapshot, at("2026-12-22", 12))
		switch {
		case tc.want == "" && len(got) != 0:
			t.Errorf("%s: suggested %+v", name, got)
		case tc.want != "" && (len(got) != 1 || got[0].Name != tc.want || got[0].Charges != tc.count):
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestStatementPatterns(t *testing.T) {
	cost := phone()
	cost.Statement = `TELCO\W+mobile`
	for text, want := range map[string]bool{"telco mobile 88": true, "PAYMENT: Phone": true, "telcomobile": false, "smartphone": false, "": false} {
		if calledIt(cost, Transaction{Description: text}) != want {
			t.Errorf("%q", text)
		}
	}
	if !strings.Contains(merchant("Phone 1234 Dec 2026"), "phone") {
		t.Fatal(merchant("Phone 1234 Dec 2026"))
	}
}

func TestAnUnlinkedTransactionIsNotRecognisedAgain(t *testing.T) {
	w := base()
	w.Costs = []PlannedCost{{ID: 1, Name: "Gym", Kind: Bill, AmountCents: dollars(50), FirstDueOn: "2026-12-20", Every: &Every{1, Months}, CreatedOn: "2026-12-01"}}
	id := w.spend("2026-12-20", 50, health, nil)
	w.on(chequingID)
	w.Transactions[len(w.Transactions)-1].Description = "GYM shoes"
	status := func() (OccurrenceStatus, []int64) {
		c := newCalculation(w.Snapshot, at("2026-12-22", 15))
		c.match()
		return c.dues[0].item.Status, c.dues[0].item.TransactionIDs
	}
	if got, ids := status(); got != Paid || !slices.Equal(ids, []int64{id}) {
		t.Fatalf("%s %v", got, ids)
	}
	w.Costs[0].Unlinked = []int64{id}
	if got, ids := status(); got != Expected || len(ids) != 0 {
		t.Fatalf("%s %v", got, ids)
	}
	// Nor is it asked about.
	wantNoWarning(t, w.position("2026-12-22"), CodeMayBePaid)
}

func TestJamesonQueenAndPetsManualLine(t *testing.T) {
	const pets int64 = 77
	w := base()
	w.Sources = nil
	w.Transactions = nil
	w.opened("2026-12-20", 1000, 0, 0)
	w.Settings.CushionCents = 0
	w.CompleteThrough = "2026-12-25"
	w.Budgets = []Budget{{Name: "personal", Lines: []BudgetLine{{ID: 1, Name: "Pets", AllocationCents: dollars(100), CategoryIDs: []int64{pets}}}}}
	w.Costs = []PlannedCost{{
		ID: 10, UserID: me, Name: "Jameson Queen", Kind: Bill, AmountCents: 19856,
		FirstDueOn: "2026-12-24", Every: &Every{1, Months}, CategoryID: ptr(pets), CreatedOn: "2026-12-01",
	}}

	// Before Jameson charges: Pets manual line = $100 unspent, Jameson = $198.56 plannedCost.
	before := w.position("2026-12-23")
	if before.Status != StatusOK || before.Limit.MonthCents != dollars(1000)-dollars(100)-19856 {
		t.Fatalf("before: limit=%+v totals=%+v", before.Limit, before.Totals)
	}

	// Jameson charges $198.56: pays the recurring bill, does NOT eat the $100 Pets manual line.
	jamesonID := w.spend("2026-12-24", 1, pets, nil)
	w.Transactions[len(w.Transactions)-1].AmountCents = 19856
	w.on(chequingID).Description = "JAMESON QUEEN VET"
	afterJameson := w.position("2026-12-24")
	if got := lineSpent(t, afterJameson, "Pets"); got != 0 {
		t.Fatalf("Pets manual line spent = %d, want 0", got)
	}
	if afterJameson.Limit.MonthCents != before.Limit.MonthCents {
		t.Fatalf("month left changed from %d to %d", before.Limit.MonthCents, afterJameson.Limit.MonthCents)
	}

	// Pet Valu charges $40 in category pets: counts against the $100 Pets manual line.
	w.spend("2026-12-25", 40, pets, nil)
	w.on(chequingID).Description = "Pet Valu"
	afterPetValu := w.position("2026-12-25")
	if got := lineSpent(t, afterPetValu, "Pets"); got != 40 {
		t.Fatalf("Pets manual line spent = %d, want 40", got)
	}
	if afterPetValu.Limit.MonthCents != before.Limit.MonthCents {
		t.Fatalf("month left changed after manual pet purchase: %d vs %d", afterPetValu.Limit.MonthCents, before.Limit.MonthCents)
	}

	// MatchMonth agrees: excludes Jameson from manual lines and returns it as the month's bill.
	matched := MatchMonth(w.Costs, w.Transactions, "2026-12-01", "2027-02-01", nil, ptr(me))
	if !slices.Equal(matched.RecurringTransactionIDs, []int64{jamesonID}) {
		t.Fatalf("excluded=%v want [%d]", matched.RecurringTransactionIDs, jamesonID)
	}
	if len(matched.Bills) != 1 || matched.Bills[0].Name != "Jameson Queen" || matched.Bills[0].PaidCents != 19856 || matched.Bills[0].Status != Paid {
		t.Fatalf("bills=%+v", matched.Bills)
	}
}

func TestFourWeekBillTwoChargeMonth(t *testing.T) {
	w := base()
	w.Sources = nil
	w.Transactions = nil
	w.opened("2026-12-01", 5000, 0, 0)
	w.Settings.CushionCents = 0
	w.CompleteThrough = "2026-12-03"
	w.Budgets = []Budget{{Name: "personal", Lines: []BudgetLine{{ID: 1, Name: "Food", AllocationCents: dollars(500), CategoryIDs: []int64{food}}}}}
	w.Costs = []PlannedCost{{
		ID: 1, UserID: me, Name: "Coffee", Kind: Subscription, AmountCents: dollars(80),
		FirstDueOn: "2026-12-02", Every: &Every{4, Weeks}, CategoryID: ptr(food), CreatedOn: "2026-12-01",
	}}

	// Before either charge: both Dec 2 and Dec 30 are counted ($160).
	p1 := w.position("2026-12-01")
	if p1.Totals.CostsCents != dollars(160) {
		t.Fatalf("two-charge costs = %d, want 160", p1.Totals.CostsCents/100)
	}

	// Dec 2 paid: $80 remains for Dec 30, Food manual line still has $0 spent.
	firstID := w.spend("2026-12-02", 80, food, nil)
	w.on(chequingID).Description = "Coffee"
	p2 := w.position("2026-12-03")
	if p2.Totals.CostsCents != dollars(80) || lineSpent(t, p2, "Food") != 0 {
		t.Fatalf("after first charge: costs=%d food=%d", p2.Totals.CostsCents/100, lineSpent(t, p2, "Food"))
	}

	// MatchMonth returns BOTH occurrences in December (Dec 2 paid, Dec 30 expected).
	matched := MatchMonth(w.Costs, w.Transactions, "2026-12-01", "2027-02-01", nil, ptr(me))
	if !slices.Equal(matched.RecurringTransactionIDs, []int64{firstID}) {
		t.Fatalf("excluded=%v", matched.RecurringTransactionIDs)
	}
	if len(matched.Bills) != 2 || matched.Bills[0].DueOn != "2026-12-02" || matched.Bills[0].Status != Paid || matched.Bills[1].DueOn != "2026-12-30" || matched.Bills[1].Status != Expected {
		t.Fatalf("bills=%+v", matched.Bills)
	}
}
