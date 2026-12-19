package deviceapi

import "context"

const FeatureDexopt = "dexopt"

// Dexopt starts Android's background compilation of apps now. It returns once the job started, not when it ends.
func (c *Client) Dexopt(ctx context.Context) error {
	var out struct {
		Started bool `json:"started"`
	}
	if err := c.Call(ctx, "packages.dexopt", struct{}{}, &out); err != nil {
		return err
	}
	if !out.Started {
		return ErrProtocol
	}
	return nil
}
