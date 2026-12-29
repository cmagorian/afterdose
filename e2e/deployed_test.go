package e2e

import (
	"os"
	"testing"
)

// TestDeployed runs the shared checks against a running instance.
//
// It reads the instance URL and two sub-accounts from the environment, and
// skips when E2E_BASE_URL is unset. Load them from .env.e2e; never print them.
func TestDeployed(t *testing.T) {
	base := os.Getenv("E2E_BASE_URL")
	if base == "" {
		t.Skip("E2E_BASE_URL is not set")
	}
	clinician := account{email: os.Getenv("E2E_CLINICIAN_EMAIL"), password: os.Getenv("E2E_CLINICIAN_PASSWORD")}
	patient := account{email: os.Getenv("E2E_PATIENT_EMAIL"), password: os.Getenv("E2E_PATIENT_PASSWORD")}
	checkAccess(t, base, clinician, patient)
}
