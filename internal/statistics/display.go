package statistics

import (
	"math/big"
	"strings"
)

func display(value, unit string, distance bool) string {
	rat := parse(value)
	if distance && unit == "km" || !distance && unit == "l" {
		return formatRat(rat)
	}
	if distance {
		return formatRat(new(big.Rat).Mul(rat, parse("0.621371192")))
	}
	if unit == "gal_imp" {
		return formatRat(new(big.Rat).Quo(rat, parse("4.54609")))
	}
	return formatRat(new(big.Rat).Quo(rat, parse("3.785411784")))
}

func displayEconomy(value string, request Request) string {
	return formatRat(displayEconomyRat(parse(value), request))
}

func displayEconomyRat(ratio *big.Rat, request Request) *big.Rat {
	if ratio == nil || ratio.Sign() == 0 {
		return new(big.Rat)
	}
	distanceFactor, volumeFactor := parse("1.609344"), parse("3.785411784")
	if request.DistanceUnit == "km" {
		distanceFactor = parse("1")
	}
	if request.VolumeUnit == "l" {
		volumeFactor = parse("1")
	}
	if request.VolumeUnit == "gal_imp" {
		volumeFactor = parse("4.54609")
	}
	if request.EconomyUnit == "volume_per_distance" {
		return new(big.Rat).Quo(new(big.Rat).Quo(distanceFactor, volumeFactor), ratio)
	}
	return new(big.Rat).Mul(ratio, new(big.Rat).Quo(volumeFactor, distanceFactor))
}

func compare(value, best string, request Request) int {
	return parse(displayEconomy(value, request)).Cmp(parse(best))
}

func displayPrice(value, unit string) string {
	factor := parse("1")
	if unit == "gal_us" {
		factor = parse("3.785411784")
	}
	if unit == "gal_imp" {
		factor = parse("4.54609")
	}
	return formatRat(new(big.Rat).Mul(parse(value), factor))
}

func displayCost(value, unit string) string {
	if unit == "mi" {
		return formatRat(new(big.Rat).Mul(parse(value), parse("1.609344")))
	}
	return value
}

func parse(value string) *big.Rat {
	rat, ok := new(big.Rat).SetString(value)
	if !ok {
		return new(big.Rat)
	}
	return rat
}

func add(left, right string) string {
	return formatRat(new(big.Rat).Add(parse(left), parse(right)))
}

func divide(left, right string) string {
	denominator := parse(right)
	if denominator.Sign() == 0 {
		return "0"
	}
	return formatRat(new(big.Rat).Quo(parse(left), denominator))
}

func formatRat(value *big.Rat) string {
	return strings.TrimRight(strings.TrimRight(value.FloatString(6), "0"), ".")
}
