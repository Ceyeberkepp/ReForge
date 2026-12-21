package main

import "gorm.io/gorm"

// The uploaded path and checksum are preconditions, never metadata updates.
// An attestation must not be carried onto a concurrently replaced image.
func (a *App) updateGoldMetadata(row GoldImage)*gorm.DB{
 return a.db.Model(&GoldImage{}).Where("id = ? AND COALESCE(image_path, '') = ? AND COALESCE(checksum, '') = ?",row.ID,row.ImagePath,row.Checksum).
  Updates(map[string]any{"name":row.Name,"os_name":row.OSName,"os_version":row.OSVersion,
   "architecture":row.Architecture,"image_version":row.ImageVersion,"sysprep_ready":row.SysprepReady,"notes":row.Notes})
}
func sameGoldMetadata(a,b GoldImage)bool{
 return a.Name==b.Name&&a.OSName==b.OSName&&a.OSVersion==b.OSVersion&&a.Architecture==b.Architecture&&
  a.ImageVersion==b.ImageVersion&&a.SysprepReady==b.SysprepReady&&a.Notes==b.Notes
}
