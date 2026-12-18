package partner

import "testing"

func TestPartnerSelfTestPlaybook(t *testing.T) {
	report, err := RunSelfTest()
	if err != nil {
		t.Fatal(err)
	}
	if !report.FirmwareGate || !report.RollbackGate || len(report.Checks) != 4 {
		t.Fatalf("incomplete partner self-test report: %+v", report)
	}
}

func TestParseSBIExactUnits(t *testing.T) {
	v, stable, err := ParseSBI("N +   1020.00 kg", "kg", "g")
	if err != nil || !stable || v != 1020000 {
		t.Fatalf("got %d stable=%v err=%v", v, stable, err)
	}
	v, stable, err = ParseSBI("N +    980.00   ", "kg", "g")
	if err != nil || stable || v != 980000 {
		t.Fatalf("expected dynamic 980000 g, got %d stable=%v err=%v", v, stable, err)
	}
	if _, _, err := ParseSBI("N +   1.0005 kg", "kg", "g"); err == nil {
		t.Fatal("accepted sub-gram SBI reading for gram target")
	}
}
