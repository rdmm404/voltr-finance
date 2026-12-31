package budgets

import (
	"context"
	"testing"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
)

func moveLines() []ReportLineData {
	line := func(id int64, name, allocation, actual string) ReportLineData {
		return ReportLineData{Line: Line{ID: id, BudgetID: 1, Name: name, AllocationAmount: allocation}, ActualAmount: actual}
	}
	return []ReportLineData{
		line(1, "Food", "600.00", "450.25"), line(2, "Fun", "300.00", "320.00"),
		line(3, "Gifts", "50.00", "-20.00"), line(4, "Twin", "1.00", "0"), line(5, "twin", "1.00", "0"),
	}
}

func TestMove(t *testing.T) {
	repo := &fakeRepository{lines: moveLines()}
	service := NewService(repo)
	move := func(from, to LineRef, amount string) error {
		_, err := service.Move(context.Background(), MoveInput{BudgetID: 1, From: from, To: to, Amount: amount, Reason: " over ", Actor: "bot"})
		return err
	}
	food, fun := LineRef{Name: " food "}, LineRef{ID: 2}

	// Down to exactly what is spent, and no further.
	if err := move(food, fun, "149.75"); err != nil {
		t.Fatal(err)
	}
	if repo.moved != (Move{FromLineID: 1, FromAmount: "450.25", ToLineID: 2, ToAmount: "449.75"}) || repo.movedBy != (Attribution{Actor: "bot", Reason: "over"}) {
		t.Fatalf("move=%+v by=%+v", repo.moved, repo.movedBy)
	}
	for name, tc := range map[string]struct {
		from, to LineRef
		amount   string
		kind     apperrors.Kind
	}{
		"below spent":        {food, fun, "149.76", apperrors.KindConflict},
		"already overspent":  {fun, food, "0.01", apperrors.KindConflict},
		"below zero":         {LineRef{ID: 3}, food, "50.01", apperrors.KindConflict},
		"same line":          {food, LineRef{ID: 1}, "1", apperrors.KindValidation},
		"another budget's":   {food, LineRef{ID: 99}, "1", apperrors.KindNotFound},
		"unknown name":       {LineRef{Name: "Rent"}, food, "1", apperrors.KindNotFound},
		"no line named":      {LineRef{}, food, "1", apperrors.KindNotFound},
		"ambiguous name":     {LineRef{Name: "twin"}, food, "1", apperrors.KindValidation},
		"zero":               {food, fun, "0", apperrors.KindValidation},
		"negative":           {food, fun, "-1", apperrors.KindValidation},
		"fraction of a cent": {food, fun, "1.001", apperrors.KindValidation},
	} {
		if err := move(tc.from, tc.to, tc.amount); !apperrors.IsKind(err, tc.kind) {
			t.Errorf("%s: error=%v", name, err)
		}
	}
	if err := move(LineRef{ID: 3}, food, "50"); err != nil {
		t.Errorf("a refunded line can be emptied: %v", err)
	}
	_, err := service.Move(context.Background(), MoveInput{BudgetID: 1, From: food, To: fun, Amount: "1", Reason: "  "})
	if !apperrors.IsKind(err, apperrors.KindValidation) {
		t.Errorf("a reason is required: %v", err)
	}
}

func TestDeleteLineIsAttributed(t *testing.T) {
	repo := &fakeRepository{}
	if err := NewService(repo).DeleteLine(context.Background(), 7, Attribution{Actor: " bot "}); err != nil || repo.deletedBy.Actor != "bot" {
		t.Fatalf("by=%+v error=%v", repo.deletedBy, err)
	}
}
