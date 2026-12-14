package main

// A one-time upgrade pauses only this worker's next assignment. The same paired
// worker resumes after the upgrade task is delivered and the new client connects.
type agentHandoff struct {
	Job     string `json:"job"`
	Version string `json:"version"`
}
