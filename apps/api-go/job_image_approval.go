package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
)

// The approval identifies the exact artifact and identity-sensitive metadata
// selected at queue time. Cosmetic edits do not invalidate an approved job.
func imageApproval(image GoldImage) string {
	fields := struct {
		ID, Path, Checksum, Version, OS, OSVersion, Architecture string
		Generalized bool
	}{
		image.ID, image.ImagePath, strings.ToLower(image.Checksum),
		image.ImageVersion, image.OSName, image.OSVersion, image.Architecture,
		image.SysprepReady,
	}
	data, _ := json.Marshal(fields) // only strings and a bool
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func validateJobImageApproval(job DeploymentJob, image GoldImage) error {
	if job.ImageID != image.ID || job.ImageApproval == "" || job.ImageApproval != imageApproval(image) {
		return fmt.Errorf("approved image changed or was not pinned; cancel this job and queue a new deployment")
	}
	return validateFreshDeploymentImage(image)
}

// Require an accessible, nonempty uploaded artifact before accepting a job.
// Its bytes are independently verified by the receiving imaging node.
func validateQueueImage(contentRoot string, image GoldImage) error {
	if err := validateFreshDeploymentImage(image); err != nil {
		return err
	}
	f, info, err := openJobImage(contentRoot, image)
	if err != nil {
		return fmt.Errorf("upload a valid gold image before queueing a deployment")
	}
	defer f.Close()
	if info.Size() <= 0 {
		return fmt.Errorf("gold image is empty")
	}
	return nil
}
