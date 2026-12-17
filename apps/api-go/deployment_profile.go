package main

import (
 "fmt"
 "sort"
 "strings"
)

// Resolve the exact approved software selection. Required profile packages
// cannot be removed, and optional packages may only come from that profile.
func deploymentSoftwareIDs(dep *Department, selected []string) ([]string, error) {
 ids := []string{}
 seen := map[string]bool{}
 allowed := map[string]bool{}
 add := func(id string) error {
  if id == "" || len(id)>80 || strings.TrimSpace(id) != id { return fmt.Errorf("invalid software package ID") }
  if !seen[id] { ids = append(ids, id); seen[id] = true }
  return nil
 }
 if dep != nil {
  for _, id := range dep.RequiredSoftware.Values() {
   if err := add(id); err != nil { return nil, err }
  }
  for _, id := range dep.OptionalSoftware.Values() { allowed[id] = true }
 }
 for _, id := range selected {
  if !allowed[id] { return nil, fmt.Errorf("selected software is not approved by the department profile") }
  if err := add(id); err != nil { return nil, err }
 }
 return ids, nil
}

// Build a deterministic, validated task-sequence catalog. Never silently omit
// missing packages or leave a partially resolved plan for the worker.
func resolveDeploymentSoftware(dep *Department, selected []string, lookup func(string) (SoftwarePackage, error)) ([]SoftwarePackage, error) {
 ids, err := deploymentSoftwareIDs(dep, selected)
 if err != nil { return nil, err }
 packages := make([]SoftwarePackage, 0, len(ids))
 for _, id := range ids {
  pkg, err := lookup(id)
  if err != nil || pkg.ID != id { return nil, fmt.Errorf("deployment references an unavailable software package") }
  packages = append(packages, pkg)
 }
 sort.SliceStable(packages, func(i, j int) bool {
  if packages[i].InstallOrder == packages[j].InstallOrder { return packages[i].ID < packages[j].ID }
  return packages[i].InstallOrder < packages[j].InstallOrder
 })
 return packages, nil
}

func (a *App) resolveJobProfile(departmentID *string, selected []string) (*Department, []SoftwarePackage, error) {
 var dep *Department
 if departmentID != nil {
  var row Department
  if *departmentID == "" || len(*departmentID)>80 || strings.TrimSpace(*departmentID)!=*departmentID || a.db.First(&row, "id = ?", *departmentID).Error != nil {
   return nil, nil, fmt.Errorf("deployment references an unavailable department profile")
  }
  dep = &row
 }
 packages, err := resolveDeploymentSoftware(dep, selected, func(id string) (SoftwarePackage, error) {
  var pkg SoftwarePackage
  err := a.db.First(&pkg, "id = ?", id).Error
  return pkg, err
 })
 return dep, packages, err
}
