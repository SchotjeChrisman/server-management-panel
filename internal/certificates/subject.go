package certificates

import (
	"serverpanel/internal/accounts"
	"serverpanel/internal/certrules"
	"serverpanel/internal/mailrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
)

// checkedSubject holds each field of "Create a certificate" to its rule, in the order of the
// form, and returns the first that breaks it at its field. The country may be typed in small
// letters. The common name must be one of the domain's names.
func checkedSubject(typed certrules.Subject, domainNames []string) (certrules.Subject, error) {
	country, err := certrules.TypedCountry(typed.Country)
	if err != nil {
		return certrules.Subject{}, &accounts.FieldError{Field: FieldCountry, Message: err.Error()}
	}
	subject := typed
	subject.Country = country
	checks := []struct {
		field string
		err   error
	}{
		{FieldState, certrules.CheckSubjectText(subject.State)},
		{FieldCity, certrules.CheckSubjectText(subject.City)},
		{FieldCompany, certrules.CheckSubjectText(subject.Company)},
		{FieldDivision, certrules.CheckDivision(subject.Division)},
		{FieldCommonName, certrules.CheckCommonName(subject.CommonName, domainNames)},
		{FieldEmail, mailrules.CheckOutsideAddress(subject.Email)},
	}
	for _, check := range checks {
		if check.err != nil {
			return certrules.Subject{}, &accounts.FieldError{Field: check.field, Message: check.err.Error()}
		}
	}
	return subject, nil
}

// subjectFields is a checked subject for a domain as the root service takes it.
func subjectFields(domain sites.Domain, subject certrules.Subject) rootapi.SubjectFields {
	return rootapi.SubjectFields{
		Username: domain.Username, Domain: domain.Name, Country: subject.Country, State: subject.State, City: subject.City,
		Company: subject.Company, Division: subject.Division, CommonName: subject.CommonName, Email: subject.Email,
	}
}
