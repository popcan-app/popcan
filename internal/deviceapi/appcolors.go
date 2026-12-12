package deviceapi

import (
	"context"
	"regexp"
	"strings"
)

const FeatureAppColors = "appColors"

var hexColor = regexp.MustCompile(`^#[0-9a-f]{6}$`)

type AppColors struct {
	Primary    string `json:"primary,omitempty"`
	Accent     string `json:"accent,omitempty"`
	Background string `json:"background,omitempty"`
}

func (c *Client) AppColors(ctx context.Context, pkg string) (AppColors, error) {
	var out AppColors
	if err := c.Call(ctx, "apps.colors", map[string]string{"package": pkg}, &out); err != nil {
		return AppColors{}, err
	}
	return AppColors{Primary: color(out.Primary), Accent: color(out.Accent), Background: color(out.Background)}, nil
}

func color(v string) string {
	if len(v) != 7 {
		return ""
	}
	v = strings.ToLower(v)
	if !hexColor.MatchString(v) {
		return ""
	}
	return v
}
