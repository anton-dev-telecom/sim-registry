package cards

import "testing"

// TestValidation checks strict 10-digit phone and IPv4 validation rules.
func TestValidation(t *testing.T) {
	for _, phone := range []string{"123456789", "12345678901", "81234567890", "+71234567890", " 0123456789", "0123456789 ", "12345-6789", "123456789a", "", "0123456789\n"} {
		if validate(Row{1: phone}) == "" {
			t.Errorf("accepted invalid phone %q", phone)
		}
	}
	for _, ip := range []string{"10.0.0.256", "300.1.1.1", "1.2.3", "1.2.3.4.5", "1.2..4", "1.2.03.4", "1.-1.2.3", "1.2.3.4/24", "1.2.3.4:80", "::ffff:192.0.2.1", "::1", " 1.2.3.4", "1.2.3.4 ", " "} {
		if validate(Row{1: "0123456789", 3: ip}) == "" {
			t.Errorf("accepted invalid IPv4 %q", ip)
		}
	}
	for _, ip := range []string{"", "0.0.0.0", "255.255.255.255", "10.0.0.1", "127.0.0.1"} {
		if validate(Row{1: "0123456789", 3: ip}) != "" {
			t.Errorf("rejected valid row with IP %q", ip)
		}
	}
}

// TestImportIPv4 checks zero-padded octet normalization and pass-through of
// malformed values.
func TestImportIPv4(t *testing.T) {
	for in, want := range map[string]string{
		"010.000.008.009": "10.0.8.9", "0000.000.000.000": "0.0.0.0", "001.1.0.255": "1.1.0.255",
		"255.255.255.255": "255.255.255.255", "01...256": "01...256", "01.0.0.0256": "01.0.0.0256", "": "", "00.1.2.3/32": "00.1.2.3/32",
	} {
		if got := ImportIPv4(in); got != want {
			t.Errorf("%q => %q, want %q", in, got, want)
		}
	}
}
