package mariadb

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const (
	hexadecimalDigits = "0123456789ABCDEF"
	decimalDigits     = "0123456789"
	fieldSeparator    = "\t"
)

// answerLines splits what the client printed in batch mode into its lines, each a list of fields.
// An empty answer has no lines.
func answerLines(output string) [][]string {
	output = strings.TrimSuffix(output, "\n")
	if output == "" {
		return nil
	}
	var lines [][]string
	for line := range strings.SplitSeq(output, "\n") {
		lines = append(lines, strings.Split(line, fieldSeparator))
	}
	return lines
}

var errNotHexadecimal = errors.New("a field is not upper-case hexadecimal")

// decodeHexadecimal reads a name the server sent as HEX(): upper-case digits only, so nothing a
// name holds can bend the answer.
func decodeHexadecimal(field string) (string, error) {
	if !consistsOf(field, hexadecimalDigits) {
		return "", errNotHexadecimal
	}
	decoded, err := hex.DecodeString(field)
	if err != nil {
		return "", errNotHexadecimal
	}
	return string(decoded), nil
}

// consistsOf says whether every byte of the text is one of the allowed ones. The empty text does.
func consistsOf(text, allowed string) bool {
	for index := range len(text) {
		if !strings.ContainsRune(allowed, rune(text[index])) {
			return false
		}
	}
	return true
}

func unexpectedLine(fields []string) error {
	return fmt.Errorf("the database server answered the unexpected line %q", strings.Join(fields, fieldSeparator))
}
