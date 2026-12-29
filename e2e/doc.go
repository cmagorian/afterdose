// Package e2e tests the whole app from the outside, over HTTP.
//
// TestLocal builds the overlay binary and runs it against fake Dexcom and
// CareLink servers. TestDeployed runs the shared checks against a running
// instance, signing in with sub-accounts from the environment.
package e2e
