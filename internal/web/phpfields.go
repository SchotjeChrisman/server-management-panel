package web

import "serverpanel/internal/sites"

// This file holds the fields that more than one form about PHP has, so that the forms call
// them by the same words: Add another domain, PHP settings of a domain and the defaults of PHP
// versions. The last two post the settings under names of their own.

// phpVersionField is the choice of a PHP version, which holds the one version the server has.
func phpVersionField() Field {
	return Field{
		Kind: Select, Name: sites.FieldPHPVersion, Label: "PHP version", Value: sites.PHPVersion,
		Options: []Option{{Value: sites.PHPVersion, Label: sites.PHPVersion}},
	}
}

func memoryLimitField(name, value string) Field {
	return Field{Kind: Text, Name: name, Label: "Memory limit", Value: value, Required: true, Autocomplete: "off"}
}

func uploadLimitField(name, value string) Field {
	return Field{Kind: Text, Name: name, Label: "Largest upload", Value: value, Required: true, Autocomplete: "off"}
}

func runSecondsField(name, value string) Field {
	return Field{Kind: Text, Name: name, Label: "Longest run time (seconds)", Value: value, Numeric: true, Required: true, Autocomplete: "off"}
}

func opcacheField(name string, isOn bool) Field {
	return Field{Kind: Switch, Name: name, Label: "OPcache", Checked: isOn, Help: "Keeps compiled scripts in memory so pages load faster."}
}
