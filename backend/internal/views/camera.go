package views

import (
	"litenvr/internal/models"
)

// CameraView is the camera as the API shows it: without the password, with the current status.
type CameraView struct {
	models.CameraRecord
	Password    *string              `json:"password,omitempty"` // never sent
	HasPassword bool                 `json:"has_password"`
	Dir         string               `json:"dir"`
	Status      *models.CameraStatus `json:"status,omitempty"`
}
