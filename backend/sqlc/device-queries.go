package sqlc

import (
	"context"

	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/samber/lo"
)

// SaveDevice saves the specified device to database, keyed by token and profileId
func (q *Queries) SaveDevice(ctx context.Context, device common.Device) error {
	return q.setDeviceToken(ctx, setDeviceTokenParams{
		Token:              device.Token,
		ProfileID:          device.ProfileID,
		UpdatedAt:          device.UpdatedAt,
		Name:               device.Name,
		Languages:          device.Languages,
		ApplicationGroupID: device.ApplicationGroupID,
		Os:                 device.Os,
		AppBuildNumber:     device.AppBuildNumber,
	})
}

// ListDevices return all devices
func (q *Queries) ListDevices(ctx context.Context) ([]common.Device, error) {
	devices, err := q.listDevices(ctx)
	if err != nil {
		return nil, err
	}
	return lo.Map(devices, func(i UsersDevice, _ int) common.Device {
		return common.Device(i)
	}), nil
}

