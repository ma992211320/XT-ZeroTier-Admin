package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func cleanupDeliveredBuilds(config AgentConfig) error {
	r, err := shortRequest(config.Connection, "GET", "/v1/cleanup", nil, nil)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode == http.StatusNoContent {
		return nil
	}
	var jobs []Job
	if err := json.NewDecoder(r.Body).Decode(&jobs); err != nil {
		return err
	}
	for _, job := range jobs {
		if !identifier.MatchString(job.ID) || !strings.HasPrefix(job.ID, "job-") || job.Worker != config.ID || !identifier.MatchString(job.Project) || !identifier.MatchString(job.Version) {
			return errors.New("invalid build cleanup identity")
		}
		directory := filepath.Join(config.Work, job.ID)
		if info, err := os.Lstat(directory); err == nil {
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return errors.New("cleanup refuses redirected task directory")
			}
			var assignment Assignment
			if err := loadJSON(filepath.Join(directory, "assignment.json"), &assignment); err != nil {
				return err
			}
			if assignment.Job.ID != job.ID || assignment.Job.Worker != config.ID {
				return errors.New("cleanup task does not belong to this worker")
			}
			if _, err := os.Stat(filepath.Join(directory, "done.json")); err != nil {
				return fmt.Errorf("build %s is not delivered; retaining it", job.ID)
			}
			if _, err := os.Stat(filepath.Join(directory, "pending.json")); !os.IsNotExist(err) {
				return errors.New("cleanup refuses an undelivered result")
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		for _, pattern := range config.ProjectOutputs[job.Project] {
			if !strings.Contains(pattern, "{job}") || !filepath.IsAbs(pattern) {
				return errors.New("managed output cleanup requires an absolute job-scoped pattern")
			}
			output := strings.NewReplacer("{job}", job.ID, "{version}", job.Version).Replace(pattern)
			if strings.Contains(output, "{") || strings.Contains(output, "}") {
				return errors.New("unknown managed output placeholder")
			}
			if err := os.RemoveAll(output); err != nil {
				return err
			}
		}
		if err := os.RemoveAll(directory); err != nil {
			return err
		}
		response, err := shortRequest(config.Connection, "POST", "/v1/jobs/"+job.ID+"/cleaned", nil, nil)
		if err != nil {
			return err
		}
		response.Body.Close()
	}
	return nil
}
