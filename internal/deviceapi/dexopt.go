package deviceapi

import "context"

const FeatureDexopt = "dexopt"

const (
	DexoptDone      = "done"
	DexoptCancelled = "cancelled"
	DexoptFailed    = "failed"
)

// DexoptState is the running or last compilation of apps. Result is empty while it runs and after the phone restarted.
type DexoptState struct {
	Running bool   `json:"running"`
	Result  string `json:"result,omitempty"`
}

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

func (c *Client) DexoptState(ctx context.Context) (DexoptState, error) {
	var out DexoptState
	err := c.Call(ctx, "packages.dexopt.state", struct{}{}, &out)
	return out, err
}

// CancelDexopt stops the compilation; what is compiled already stays. Running means that it did not stop in time.
func (c *Client) CancelDexopt(ctx context.Context) (DexoptState, error) {
	var out DexoptState
	err := c.Call(ctx, "packages.dexopt.cancel", struct{}{}, &out)
	return out, err
}
