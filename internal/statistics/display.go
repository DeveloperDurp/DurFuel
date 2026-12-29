package statistics

import (
	"cmp"
	"math/big"
	"strings"
)

var kmPerMile = big.NewRat(1609344, 1000000)

// Factors express one display unit in canonical kilometres or litres.
type displayUnits struct {
	km, litres *big.Rat
	inverse    bool
	places     uint8
}

func unitsFor(request Request) displayUnits {
	u := displayUnits{
		km: big.NewRat(1, 1), litres: big.NewRat(1, 1),
		places:  request.DecimalPlaces,
		inverse: request.EconomyUnit == "volume_per_distance",
	}
	if request.DistanceUnit == "mi" {
		u.km = kmPerMile
	}
	switch request.VolumeUnit {
	case "gal_us":
		u.litres = big.NewRat(3785411784, 1000000000)
	case "gal_imp":
		u.litres = big.NewRat(454609, 100000)
	}
	return u
}

func (u displayUnits) economy(kmPerLitre *big.Rat) *big.Rat {
	value := new(big.Rat).Mul(kmPerLitre, u.litres)
	value.Quo(value, u.km)
	if u.inverse && value.Sign() != 0 {
		value.Inv(value)
	}
	return value
}

func (u displayUnits) display(value, factor *big.Rat) string {
	return u.format(new(big.Rat).Quo(value, factor))
}

func (u displayUnits) format(value *big.Rat) string {
	text := value.FloatString(int(cmp.Or(u.places, 6)))
	return strings.TrimRight(strings.TrimRight(text, "0"), ".")
}
