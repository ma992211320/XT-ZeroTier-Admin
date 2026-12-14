package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

func readConnection(path string) (Connection, error) {
	var c Connection
	if err := loadJSON(path, &c); err != nil {
		return c, err
	}
	return c, c.validate()
}
func getJob(c Connection, id string) (Job, error) {
	var job Job
	if !identifier.MatchString(id) {
		return job, errors.New("invalid job ID")
	}
	r, err := shortRequest(c, "GET", "/v1/jobs/"+id, nil, nil)
	if err != nil {
		return job, err
	}
	defer r.Body.Close()
	err = json.NewDecoder(r.Body).Decode(&job)
	return job, err
}
func fetchResult(c Connection, job Job, output string) error {
	if job.ResultSHA256 == "" {
		return fmt.Errorf("task %s has no uploaded result: %s", job.ID, job.Error)
	}
	if !identifier.MatchString(job.ID) {
		return errors.New("invalid job ID")
	}
	if err := os.MkdirAll(output, 0700); err != nil {
		return err
	}
	final := filepath.Join(output, job.ID)
	if _, err := os.Lstat(final); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("destination already exists: %s", final)
	}
	dir, err := os.MkdirTemp(output, ".receiving-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	archive := filepath.Join(dir, "result.zip")
	if err := download(context.Background(), c, "/v1/jobs/"+job.ID+"/result", archive, job.ResultSHA256, nil); err != nil {
		return err
	}
	if err := extractZip(archive, filepath.Join(dir, "unpacked")); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(dir, "unpacked"), final); err != nil {
		return err
	}
	fmt.Println("Result and build.log returned to", final)
	return nil
}
func submitMain(args []string) error {
	f := flag.NewFlagSet("submit", flag.ContinueOnError)
	config := f.String("config", filepath.Join(defaultConfigDir(), "submit.json"), "initiator config")
	source := f.String("source", "", "prepared source directory")
	platform := f.String("platform", "windows", "windows, darwin or linux")
	arch := f.String("arch", "", "native CPU architecture: amd64, arm64, 386")
	worker := f.String("worker", "", "optional specific worker ID")
	project := f.String("project", "", "project ID for validation and build retention")
	version := f.String("version", "", "project build version")
	environment := f.String("environment", "", "required prepared worker environment")
	sourceJobs := f.String("source-jobs", "", "comma-separated jobs whose immutable source must be retained")
	recipe := f.String("recipe", "demo", "locally configured recipe name")
	wait := f.Bool("wait", false, "wait and automatically download results to initiating computer")
	waitSeconds := f.Int("timeout", 7200, "maximum wait seconds; queued jobs are retained after timeout")
	output := f.String("output", "artifacts", "local result directory")
	if err := f.Parse(args); err != nil {
		return err
	}
	c, err := readConnection(*config)
	if err != nil {
		return err
	}
	if *source == "" {
		return errors.New("--source must specify a prepared source directory")
	}
	root, err := filepath.Abs(*source)
	if err != nil {
		return err
	}
	info, err := os.Stat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("source is not a directory")
	}
	dir, err := os.MkdirTemp("", "xt-build-source-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "source.zip")
	if err := zipSource(root, file); err != nil {
		return err
	}
	if err := validateZip(file); err != nil {
		return err
	}
	info, err = os.Stat(file)
	if err != nil {
		return err
	}
	if info.Size() > maxArchive {
		return errors.New("source archive exceeds 2 GiB")
	}
	hash, err := fileSHA(file)
	if err != nil {
		return err
	}
	stream, err := os.Open(file)
	if err != nil {
		return err
	}
	defer stream.Close()
	r, err := c.request(context.Background(), "POST", "/v1/jobs", stream, map[string]string{"X-Platform": *platform, "X-Arch": *arch, "X-Recipe": *recipe, "X-Worker": *worker, "X-SHA256": hash, "X-Project": *project, "X-Version": *version, "X-Environment": *environment, "X-Source-Jobs": *sourceJobs})
	if err != nil {
		return err
	}
	var job Job
	err = json.NewDecoder(io.LimitReader(r.Body, 65536)).Decode(&job)
	r.Body.Close()
	if err != nil {
		return err
	}
	fmt.Println("Queued", job.ID, "for", job.Platform, job.Arch, "recipe", job.Recipe)
	if !*wait {
		return nil
	}
	deadline := time.Now().Add(time.Duration(*waitSeconds) * time.Second)
	last := ""
	for time.Now().Before(deadline) {
		jobID := job.ID
		job, err = getJob(c, jobID)
		if err != nil {
			return fmt.Errorf("task remains on server; resume with fetch --job %s: %w", jobID, err)
		}
		if job.Status != last {
			fmt.Println("Status:", job.Status, "worker:", job.Worker)
			last = job.Status
		}
		if job.Status == "succeeded" || job.Status == "failed" {
			if job.ResultSHA256 != "" {
				if err := fetchResult(c, job, *output); err != nil {
					return err
				}
			}
			if job.Status == "failed" {
				return errors.New(job.Error)
			}
			return nil
		}
		time.Sleep(2 * time.Second)
	}
	return fmt.Errorf("wait timed out; task %s is retained; use status/fetch later", job.ID)
}
func statusMain(args []string) error {
	f := flag.NewFlagSet("status", flag.ContinueOnError)
	config := f.String("config", filepath.Join(defaultConfigDir(), "submit.json"), "initiator config")
	id := f.String("job", "", "job ID; omit to list all jobs")
	workers := f.Bool("workers", false, "list workers and last contact time")
	if err := f.Parse(args); err != nil {
		return err
	}
	c, err := readConnection(*config)
	if err != nil {
		return err
	}
	path := "/v1/jobs"
	if *workers {
		path = "/v1/workers"
	} else if *id != "" {
		if !identifier.MatchString(*id) {
			return errors.New("invalid job ID")
		}
		path += "/" + *id
	}
	r, err := shortRequest(c, "GET", path, nil, nil)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	_, err = io.Copy(os.Stdout, r.Body)
	return err
}
func fetchMain(args []string) error {
	f := flag.NewFlagSet("fetch", flag.ContinueOnError)
	config := f.String("config", filepath.Join(defaultConfigDir(), "submit.json"), "initiator config")
	id := f.String("job", "", "completed job ID")
	output := f.String("output", "artifacts", "local result directory")
	if err := f.Parse(args); err != nil {
		return err
	}
	c, err := readConnection(*config)
	if err != nil {
		return err
	}
	job, err := getJob(c, *id)
	if err != nil {
		return err
	}
	return fetchResult(c, job, *output)
}
