package profile

import "testing"

func TestCheckEndpoint(t *testing.T) {
	for _, tc := range []struct {
		url   string
		allow bool
		ok    bool
	}{
		{"https://api.backend.ai", false, true},
		{"http://127.0.0.1:8091", false, true},
		{"http://localhost:8091", false, true},
		{"http://[::1]:8091", false, true},
		{"http://10.60.8.197:8081", false, false},
		{"http://10.60.8.197:8081", true, true},
		{"ftp://x", true, false},
		{"not a url", true, false},
	} {
		if err := CheckEndpoint(tc.url, tc.allow); (err == nil) != tc.ok {
			t.Errorf("CheckEndpoint(%q, %v) = %v", tc.url, tc.allow, err)
		}
	}
}

func TestValidName(t *testing.T) {
	for n, ok := range map[string]bool{"devlab": true, "prod.eu-1": true, "": false, "-x": false, "a b": false, "a/b": false} {
		if ValidName(n) != ok {
			t.Errorf("ValidName(%q) != %v", n, ok)
		}
	}
}
