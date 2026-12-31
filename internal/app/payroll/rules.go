package payroll

import "math"

// rules are one year's income tax and payroll contributions, in dollars.
type rules struct {
	cppRate float64
	// cppBaseRate is the part of cppRate that earns a tax credit. The rest is the
	// enhancement, which is deducted from income instead.
	cppBaseRate  float64
	cppExemption float64
	cppMaximum   float64
	cppCeiling   float64 // YMPE
	cpp2Rate     float64
	cpp2Maximum  float64
	cpp2Ceiling  float64 // YAMPE
	eiRate       float64
	eiMaximum    float64
	eiCeiling    float64
	employment   float64 // the Canada employment amount
	federal      schedule
	provincial   schedule
	surtax       []bracket // on provincial tax; the rates add up
}

type schedule struct {
	basic    float64 // the basic personal amount
	least    float64 // what is left of it above the last bracket; zero is all
	brackets []bracket
}

// personal is the basic personal amount of an income. The federal one shrinks
// evenly over the next to last bracket.
func (s schedule) personal(income float64) float64 {
	if s.least == 0 {
		return s.basic
	}
	from, to := s.brackets[len(s.brackets)-2].over, s.brackets[len(s.brackets)-1].over
	return s.basic - (s.basic-s.least)*clamp((income-from)/(to-from), 1)
}

// bracket applies its rate above its threshold.
type bracket struct{ over, rate float64 }

// Ontario. Each January the CRA publishes the next year's figures in T4127:
// https://www.canada.ca/en/revenue-agency/services/forms-publications/payroll/t4127-payroll-deductions-formulas.html
// A year after the last one here uses the last one.
var years = map[int]rules{
	2026: {
		cppRate: .0595, cppBaseRate: .0495, cppExemption: 3500, cppMaximum: 4230.45, cppCeiling: 74600,
		cpp2Rate: .04, cpp2Maximum: 416, cpp2Ceiling: 85000,
		eiRate: .0163, eiMaximum: 1123.07, eiCeiling: 68900, employment: 1501,
		federal:    schedule{16452, 14829, []bracket{{0, .14}, {58523, .205}, {117045, .26}, {181440, .29}, {258482, .33}}},
		provincial: schedule{12989, 0, []bracket{{0, .0505}, {53891, .0915}, {107785, .1116}, {150000, .1216}, {220000, .1316}}},
		surtax:     []bracket{{5818, .20}, {7446, .36}},
	},
	2027: {
		cppRate: .0575, cppBaseRate: .0475, cppExemption: 3500, cppMaximum: 4209, cppCeiling: 76700,
		cpp2Rate: .04, cpp2Maximum: 428, cpp2Ceiling: 87400,
		eiRate: .0164, eiMaximum: 1161.12, eiCeiling: 70800, employment: 1540,
		federal:    schedule{16879, 15214, []bracket{{0, .14}, {60044, .205}, {120088, .26}, {186157, .29}, {265203, .33}}},
		provincial: schedule{13261, 0, []bracket{{0, .0505}, {55023, .0915}, {110049, .1116}, {150000, .1216}, {220000, .1316}}},
		surtax:     []bracket{{5940, .20}, {7603, .36}},
	},
}

const firstYear, lastYear = 2026, 2027

func rulesFor(year int) rules { return years[min(max(year, firstYear), lastYear)] }

// LastYear is the last year whose tax rules are known; later ones reuse them.
const LastYear = lastYear

func progressive(income float64, brackets []bracket) float64 {
	total := 0.0
	for i, b := range brackets {
		if income <= b.over {
			break
		}
		top := income
		if i+1 < len(brackets) {
			top = math.Min(income, brackets[i+1].over)
		}
		total += (top - b.over) * b.rate
	}
	return total
}

// healthPremium is the Ontario Health Premium. Its bands are not indexed.
func healthPremium(income float64) float64 {
	for _, band := range []struct{ over, base, rate, most float64 }{
		{200000, 750, .25, 900}, {72000, 600, .25, 750}, {48000, 450, .25, 600}, {36000, 300, .06, 450}, {20000, 0, .06, 300},
	} {
		if income > band.over {
			return math.Min(band.most, band.base+(income-band.over)*band.rate)
		}
	}
	return 0
}

// incomeTax is a year's tax on a salary, less retirement savings that shelter
// part of it. Contributions follow the salary, which those savings do not lower.
func (r rules) incomeTax(salary, sheltered float64) float64 {
	cpp := math.Min(r.cppMaximum, r.cppRate*math.Max(0, math.Min(salary, r.cppCeiling)-r.cppExemption))
	base := cpp * r.cppBaseRate / r.cppRate
	cpp2 := math.Min(r.cpp2Maximum, r.cpp2Rate*math.Max(0, math.Min(salary, r.cpp2Ceiling)-r.cppCeiling))
	ei := math.Min(r.eiMaximum, r.eiRate*math.Min(salary, r.eiCeiling))
	taxable := math.Max(0, salary-sheltered-(cpp-base)-cpp2)
	tax := func(s schedule, extra float64) float64 {
		return math.Max(0, progressive(taxable, s.brackets)-(s.personal(taxable)+extra+base+ei)*s.brackets[0].rate)
	}
	provincial := tax(r.provincial, 0)
	total := tax(r.federal, math.Min(salary, r.employment)) + provincial + healthPremium(taxable)
	for _, s := range r.surtax {
		total += s.rate * math.Max(0, provincial-s.over)
	}
	return total
}
