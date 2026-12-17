package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const maxDeploymentBatch = 48

type batchDeploymentInput struct {
	HostIDs []string `json:"host_ids"`
	ImageID string `json:"image_id"`
	DepartmentID *string `json:"department_id"`
	OptionalSoftware []string `json:"optional_software"`
}

func validateBatchHosts(ids []string) error {
	if len(ids) == 0 || len(ids) > maxDeploymentBatch {
		return fmt.Errorf("select between 1 and %d devices", maxDeploymentBatch)
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" || len(id) > 80 || id != strings.TrimSpace(id) || seen[id] {
			return fmt.Errorf("device IDs must be nonempty and unique")
		}
		seen[id] = true
	}
	return nil
}

// Each endpoint receives a separate deployment job. Insertion is atomic:
// a failed batch cannot leave a subset of selected endpoints queued.
func (a *App) createDeploymentBatch(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdminPermission(w, r, "deployments.create") { return }
	var input batchDeploymentInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || strings.TrimSpace(input.ImageID) == "" || len(input.ImageID) > 80 || input.ImageID != strings.TrimSpace(input.ImageID) {
		writeJSON(w, 400, map[string]string{"detail":"invalid batch deployment request"})
		return
	}
	if err := validateBatchHosts(input.HostIDs); err != nil {
		writeJSON(w, 422, map[string]string{"detail":err.Error()})
		return
	}
	var image GoldImage
	if err := a.db.First(&image, "id = ?", input.ImageID).Error; err != nil {
		writeJSON(w, 404, map[string]string{"detail":"image not found"})
		return
	}
	if err := validateQueueImage(a.cfg.ContentRoot, image); err != nil {
		writeJSON(w, 422, map[string]string{"detail":err.Error()})
		return
	}
	if _, _, err := a.resolveJobProfile(input.DepartmentID, input.OptionalSoftware); err != nil {
		writeJSON(w, 422, map[string]string{"detail":err.Error()})
		return
	}
	rows := make([]DeploymentJob, 0, len(input.HostIDs))
	now := time.Now().UTC()
	for _, id := range input.HostIDs {
		rows = append(rows, DeploymentJob{
			ID: uuid.NewString(), HostID:id, ImageID:input.ImageID, ImageApproval:imageApproval(image),
			DepartmentID:input.DepartmentID, OptionalSoftware:list(input.OptionalSoftware),
			Status:"queued", CurrentStep:"Queued", CreatedAt:now,
		})
	}
	var invalidTargets, activeTargets bool
	err := a.db.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&Host{}).Where("id IN ?", input.HostIDs).Count(&count).Error; err != nil { return err }
		if count != int64(len(input.HostIDs)) {
			invalidTargets = true
			return fmt.Errorf("one or more selected hosts no longer exist")
		}
		if err := tx.Model(&DeploymentJob{}).Where("host_id IN ? AND status IN ?", input.HostIDs, []string{"queued","waiting","running"}).Count(&count).Error; err != nil { return err }
		if count != 0 {
			activeTargets = true
			return fmt.Errorf("a selected host already has an active deployment")
		}
		return tx.Create(&rows).Error
	})
	if err != nil {
		if invalidTargets {
			writeJSON(w, 404, map[string]string{"detail":"one or more selected hosts no longer exist"})
		} else if activeTargets {
			writeJSON(w, 409, map[string]string{"detail":"a selected host already has an active deployment"})
		} else {
			writeJSON(w, 503, map[string]string{"detail":"batch could not be queued"})
		}
		return
	}
	out := make([]DeploymentDTO, 0, len(rows))
	for _, row := range rows {
		a.audit(r, "create", "deployment", row.ID, true, "batch deployment")
		out = append(out, deploymentDTO(row))
	}
	writeJSON(w, 201, map[string]any{"count":len(out), "deployments":out})
}
