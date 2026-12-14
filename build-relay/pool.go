package main

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"
)

func contains(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}

func buildGroup(job Job) string { return job.Project + "/" + job.Platform + "/" + job.Arch }

func occupyingMachine(r Record) bool {
	return r.Job.Status == "running" || (r.Job.Error == cancelledError && r.Job.ResultSHA256 == "" && time.Now().Before(r.Expires))
}

func (b *broker) retainedBuilds() map[string]Job {
	keep := map[string]Job{}
	for _, record := range b.jobs {
		job := record.Job
		if job.Project == "" || job.Accepted.IsZero() || job.Pruned {
			continue
		}
		previous, ok := keep[buildGroup(job)]
		if !ok || job.Created.After(previous.Created) {
			keep[buildGroup(job)] = job
		}
	}
	return keep
}

func (b *broker) cleanupEligible(id string) bool {
	r, ok := b.jobs[id]
	if !ok || r.Job.Project == "" || occupyingMachine(r) || (r.Job.Status != "succeeded" && r.Job.Status != "failed") {
		return false
	}
	keep := b.retainedBuilds()
	latest, ok := keep[buildGroup(r.Job)]
	if !ok || latest.ID == id || !r.Job.Created.Before(latest.Created) {
		return false
	}
	for _, other := range b.jobs {
		retained := keep[buildGroup(other.Job)].ID == other.Job.ID
		if other.Job.Status == "queued" || occupyingMachine(other) || retained {
			if contains(other.Job.SourceJobs, id) {
				return false
			}
		}
	}
	return true
}

func (b *broker) cleanupPlan(worker string) []Job {
	jobs := []Job{}
	for _, r := range b.jobs {
		if r.Job.Worker == worker && !r.Job.WorkerCleaned && b.cleanupEligible(r.Job.ID) {
			jobs = append(jobs, r.Job)
		}
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].Created.Before(jobs[j].Created) })
	return jobs
}

func (b *broker) acceptBuild(w http.ResponseWriter, req *http.Request, record Record) {
	if record.Job.Project == "" || record.Job.Status != "succeeded" || record.Job.ResultSHA256 == "" || record.Job.Pruned || !same(req.Header.Get("X-Result-SHA256"), record.Job.ResultSHA256) {
		http.Error(w, "acceptance requires a named successful build and its verified result checksum", 409)
		return
	}
	if record.Job.Accepted.IsZero() {
		record.Job.Accepted = time.Now().UTC()
		if err := b.commit(record); err != nil {
			http.Error(w, "could not persist acceptance", 500)
			return
		}
	}
	for id, r := range b.jobs {
		if r.Job.Pruned || !b.cleanupEligible(id) {
			continue
		}
		for _, name := range []string{"source.zip", "result.zip"} {
			if err := os.Remove(filepath.Join(b.config.Data, id, name)); err != nil && !os.IsNotExist(err) {
				http.Error(w, "acceptance saved; archive cleanup needs retry", 500)
				return
			}
		}
		r.Job.Pruned = true
		if err := b.commit(r); err != nil {
			http.Error(w, "could not persist pruning", 500)
			return
		}
	}
	jsonReply(w, record.Job)
}
