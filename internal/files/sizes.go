package files

import (
	"math"
	"strconv"
	"strings"
)

// sizeUnits are the units of a size from KB up, each 1024 of the one before.
var sizeUnits = []string{"KB", "MB", "GB"}

const (
	unitStep = 1024
	// oneDecimalBelow is the number up to which a size gets a decimal.
	oneDecimalBelow = 10
)

// SizeText writes a size in bytes: "405 B" below 1024 bytes, then in KB, MB or GB in steps of
// 1024, with one decimal while the number is below 10 and the decimal is not 0: "3.4 KB",
// "212 KB", "10 MB".
func SizeText(bytes int64) string {
	if bytes < unitStep {
		return strconv.FormatInt(bytes, 10) + " B"
	}
	number := float64(bytes) / unitStep
	unit := 0
	// A number that would be written as 1024 is one of the next unit.
	for unit < len(sizeUnits)-1 && math.Round(number) >= unitStep {
		number /= unitStep
		unit++
	}
	return numberText(number) + " " + sizeUnits[unit]
}

// numberText writes a number with one decimal below 10, without it when it is 0, and as a whole
// number from 10 on.
func numberText(number float64) string {
	if number >= oneDecimalBelow {
		return strconv.FormatFloat(number, 'f', 0, 64)
	}
	return strings.TrimSuffix(strconv.FormatFloat(number, 'f', 1, 64), ".0")
}
