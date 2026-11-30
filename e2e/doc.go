// Package e2e holds end-to-end tests of the built provider binary: the real
// terraform CLI loads it through dev_overrides and applies, plans, imports
// and destroys a configuration against a real Uptime Kuma.
//
// The tests are gated behind the "e2e" build tag, so they are excluded from
// the normal test run, and use the instance internal/kumatest points at.
// make e2e runs them; so does the ci workflow's "e2e" job.
package e2e
