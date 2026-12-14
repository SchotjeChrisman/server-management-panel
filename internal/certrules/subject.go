package certrules

import (
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"
	"fmt"
	"slices"

	"serverpanel/internal/mailrules"
	"serverpanel/internal/plaintext"
)

const countryLetters = 2

var (
	subjectTextRule  = plaintext.Rule{MinLength: 1, MaxLength: MaxSubjectFieldBytes}
	divisionTextRule = plaintext.Rule{MaxLength: MaxSubjectFieldBytes}

	// emailAddressAttribute is PKCS #9's emailAddress, which pkix.Name has no field for.
	emailAddressAttribute = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 1}
)

var (
	errNoCountry          = errors.New("Give the two letters of a country, such as NL.")
	errSubjectFieldBytes  = fmt.Errorf("Use at most %d bytes; a letter outside A to Z takes two or more.", MaxSubjectFieldBytes)
	errNoNameOfThisDomain = errors.New("Give one of this domain's names, such as www.example.com.")
	errCommonNameTooLong  = fmt.Errorf("Use a name of at most %d characters.", MaxSubjectFieldBytes)
)

// Subject is what the fields of "Create a certificate" put in a certificate or request, and
// nothing else: no file name, no command, no line of a configuration file.
type Subject struct {
	Country    string
	State      string
	City       string
	Company    string
	Division   string
	CommonName string
	Email      string
}

// Check holds every field to its rule and returns the first that breaks it, named by its label.
// The common name must be one of the domain's names.
func (subject Subject) Check(domainNames []string) error {
	fields := []struct {
		label string
		err   error
	}{
		{"2-letter country code", CheckCountry(subject.Country)},
		{"State / province", CheckSubjectText(subject.State)},
		{"City", CheckSubjectText(subject.City)},
		{"Company", CheckSubjectText(subject.Company)},
		{"Company division", CheckDivision(subject.Division)},
		{"Common name", CheckCommonName(subject.CommonName, domainNames)},
		{"E-mail", mailrules.CheckOutsideAddress(subject.Email)},
	}
	for _, field := range fields {
		if field.err != nil {
			return fmt.Errorf("%s: %w", field.label, field.err)
		}
	}
	return nil
}

// Name is the subject as a certificate or request holds it. The e-mail address goes in as
// emailAddress with the type IA5String, which PKCS #9 gives it.
func (subject Subject) Name() pkix.Name {
	name := pkix.Name{
		Country:      []string{subject.Country},
		Province:     []string{subject.State},
		Locality:     []string{subject.City},
		Organization: []string{subject.Company},
		CommonName:   subject.CommonName,
		ExtraNames: []pkix.AttributeTypeAndValue{{
			Type:  emailAddressAttribute,
			Value: asn1.RawValue{Tag: asn1.TagIA5String, Bytes: []byte(subject.Email)},
		}},
	}
	if subject.Division != "" {
		name.OrganizationalUnit = []string{subject.Division}
	}
	return name
}

// TypedCountry makes small letters of a typed country code capital and checks it by its rule.
func TypedCountry(typed string) (string, error) {
	country := upperASCII(typed)
	if err := CheckCountry(country); err != nil {
		return "", err
	}
	return country, nil
}

// CheckCountry is the rule of a country code: two letters A to Z.
func CheckCountry(country string) error {
	if len(country) != countryLetters {
		return errNoCountry
	}
	for _, letter := range []byte(country) {
		if letter < 'A' || letter > 'Z' {
			return errNoCountry
		}
	}
	return nil
}

// upperASCII makes a to z capital and leaves every other byte as it is.
func upperASCII(text string) string {
	raised := []byte(text)
	for index, character := range raised {
		if character >= 'a' && character <= 'z' {
			raised[index] = character - ('a' - 'A')
		}
	}
	return string(raised)
}

// CheckSubjectText is the rule of "State / province", "City" and "Company": a one-line text of 1
// to 64 bytes.
func CheckSubjectText(text string) error {
	return checkSubjectText(subjectTextRule, text)
}

// CheckDivision is the rule of "Company division": a one-line text of 0 to 64 bytes.
func CheckDivision(text string) error {
	return checkSubjectText(divisionTextRule, text)
}

// checkSubjectText holds a text to the panel's text rule, which counts characters, and to the
// bound in bytes besides.
func checkSubjectText(rule plaintext.Rule, text string) error {
	if _, err := rule.Check(text); err != nil {
		return err
	}
	if len(text) > MaxSubjectFieldBytes {
		return errSubjectFieldBytes
	}
	return nil
}

// CheckCommonName is the rule of "Common name": one of the domain's names, of at most 64 bytes.
func CheckCommonName(name string, domainNames []string) error {
	if !slices.Contains(domainNames, name) {
		return errNoNameOfThisDomain
	}
	if len(name) > MaxSubjectFieldBytes {
		return errCommonNameTooLong
	}
	return nil
}
