//go:build wkeep_begin_contract

package main

// Explicit private compatibility preview only. This enables typed request
// parsing and the fail-closed response, NOT access to allocation. A real
// trusted launcher is intentionally not registered by this build.
func configuredBeginStartup()beginStartup{return beginStartup{optedIn:true}}
