package forecast_test

import "rdmm404/voltr-finance/internal/app/forecast"

// ontario2027 is the 2027 federal and Ontario schedule, from CRA's T4127
// (effective January 1, 2027) and its CPP, CPP2 and EI rate pages.
func ontario2027() forecast.TaxTable {
	table := ontario2026(1)
	brackets := func(b []forecast.Bracket, thresholds ...float64) {
		for i, v := range thresholds {
			b[i].Threshold = cents(v)
		}
	}
	// The base CPP rate fell from 4.95% to 4.75% this year.
	table.CPPRate, table.CPPBaseRate, table.CPPMaximum, table.YMPE = .0575, .0475, cents(4209), cents(76700)
	table.CPP2Maximum, table.YAMPE = cents(428), cents(87400)
	table.EIRate, table.EIMaximum, table.EIInsurable = .0164, cents(1161.12), cents(70800)
	table.EmploymentAmount = cents(1540)
	brackets(table.Federal.Brackets, 0, 60044, 120088, 186157, 265203)
	table.Federal.BasicPersonal = cents(16879)
	brackets(table.Provincial.Brackets, 0, 55023, 110049, 150000, 220000)
	table.Provincial.BasicPersonal = cents(13261)
	brackets(table.Surtax, 5940, 7603)
	return table
}
