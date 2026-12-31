// Package forecast projects a household's cash month by month: take-home pay,
// recurring costs and one-offs, and how the cash left above a chequing floor
// fills savings goals.
//
// It is pure: no database, HTTP or clock. Everything it knows arrives in Input.
//
// Money crosses the package boundary as int64 Cents. Inside, the projection
// runs in unrounded float64 dollars and each output figure is rounded once, so
// printed rows may disagree with their own sum by a cent or two. Rounding every
// step instead would drift away from the model this package was ported from.
package forecast
