package uispec

import "testing"

func TestReviewsProps(t *testing.T) {
	for spec, ok := range map[string]bool{
		`{"type":"Reviews"}`: true,
		`{"type":"Reviews","props":{"thread":"k3f9a2","review":"rv-0123abcd"}}`: true,
		`{"type":"Reviews","thread":"k3f9a2"}`:                                  true,
		`{"type":"Reviews","props":{"thread":{"$state":"/t"}}}`:                 true,
		`{"type":"Reviews","props":{"thread":"../api"}}`:                        false,
		`{"type":"Reviews","props":{"review":"rv 1"}}`:                          false,
		`{"type":"Reviews","props":{"thread":3}}`:                               false,
	} {
		if _, err := Normalize([]byte(spec)); (err == nil) != ok {
			t.Errorf("%s: %v", spec, err)
		}
	}
}
