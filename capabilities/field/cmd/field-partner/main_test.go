package main

import "testing"

func TestPartnerCLISelfTest(t *testing.T) {
	if err := run([]string{"selftest"}); err != nil {
		t.Fatal(err)
	}
}
