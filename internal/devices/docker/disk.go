package docker

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/devices"
)

const (
	maxDiskImages = 16
	// agentsRepo has the images skills and external agents' commands run in. No container uses the second between runs.
	agentsRepo = "ghcr.io/popcan-app/agents"
)

type dfReport struct {
	Images []struct {
		ID          string   `json:"Id"`
		RepoTags    []string `json:"RepoTags"`
		RepoDigests []string `json:"RepoDigests"`
		Size        int64    `json:"Size"`
	} `json:"Images"`
	Containers []struct {
		ID      string            `json:"Id"`
		Names   []string          `json:"Names"`
		ImageID string            `json:"ImageID"`
		Labels  map[string]string `json:"Labels"`
		SizeRw  int64             `json:"SizeRw"`
	} `json:"Containers"`
	Volumes []struct {
		Name      string            `json:"Name"`
		Labels    map[string]string `json:"Labels"`
		UsageData struct {
			Size int64 `json:"Size"`
		} `json:"UsageData"`
	} `json:"Volumes"`
}

type imageLayers struct {
	RootFS struct {
		Layers []string `json:"Layers"`
	} `json:"RootFS"`
}

type historyEntry struct {
	Size int64 `json:"Size"`
}

func agentVolume(name string, labels map[string]string) bool {
	return labels[labelAgent] != "" || strings.HasPrefix(name, "popcan-agent-")
}

func volumeOwner(name string) (id string, snapshot, ok bool) {
	rest, found := strings.CutPrefix(name, "popcan-")
	if !found {
		return "", false, false
	}
	if id, found := strings.CutSuffix(rest, "-data"); found && devices.ValidID(id) {
		return id, false, true
	}
	if id, _, found := strings.Cut(rest, "-snap-"); found && devices.ValidID(id) {
		return id, true, true
	}
	return "", false, false
}

func containerName(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return strings.TrimPrefix(names[0], "/")
}

func imageKey(id string) string {
	return strings.TrimPrefix(id, "sha256:")
}

func sameID(a, b string) bool {
	a, b = strings.TrimPrefix(a, "sha256:"), strings.TrimPrefix(b, "sha256:")
	return a != "" && b != "" && (strings.HasPrefix(a, b) || strings.HasPrefix(b, a))
}

func (p *Provider) DiskUsage(ctx context.Context, keep string) (devices.DiskUsage, error) {
	c, e := p.config(ctx)
	var df dfReport
	q := url.Values{"type": {"image", "container", "volume"}}
	if err := e.do(ctx, http.MethodGet, "/system/df", q, nil, &df); err != nil {
		return devices.DiskUsage{}, mapErr(err)
	}
	selfImage := ""
	if c.Self != "" {
		if self, err := p.inspect(ctx, e, c.Self); err == nil {
			selfImage = self.ImageID
		}
	}

	byDevice := map[string]*devices.DeviceDisk{}
	disk := func(id string) *devices.DeviceDisk {
		d, ok := byDevice[id]
		if !ok {
			d = &devices.DeviceDisk{ID: id}
			byDevice[id] = d
		}
		return d
	}
	var out devices.DiskUsage
	for _, v := range df.Volumes {
		size := max(v.UsageData.Size, 0)
		if agentVolume(v.Name, v.Labels) {
			out.Agents += size
			continue
		}
		if v.Labels[labelBackup] != "" {
			out.Backups += size
			continue
		}
		id, snap, ok := volumeOwner(v.Name)
		if !ok {
			continue
		}
		switch {
		case snap:
			disk(id).Snapshots += size
		default:
			disk(id).Data += size
		}
	}

	roles := map[string]devices.ImageRole{}
	claim := func(imageID string, role devices.ImageRole) {
		imageID = imageKey(imageID)
		if imageID == "" {
			return
		}
		if had, ok := roles[imageID]; !ok || slices.Index(devices.ImageRoles, role) < slices.Index(devices.ImageRoles, had) {
			roles[imageID] = role
		}
	}
	for _, ct := range df.Containers {
		l := ct.Labels
		switch {
		case l[labelRole] == roleAndroid:
			claim(ct.ImageID, devices.ImageDevice)
		case l[labelRole] == roleSidecar, l[labelRole] == roleHelper, l[labelRole] == roleTrial:
			claim(ct.ImageID, devices.ImageServer)
		case l[labelAgent] != "", l[labelRunner] != "":
			claim(ct.ImageID, devices.ImageAgents)
		}
		if selfImage != "" && (sameID(ct.ID, c.Self) || containerName(ct.Names) == c.Self) {
			claim(ct.ImageID, devices.ImageServer)
		}
		if id := l[labelDevice]; devices.ValidID(id) && ct.SizeRw > 0 && (l[labelRole] == roleAndroid || l[labelRole] == roleSidecar) {
			disk(id).Containers += ct.SizeRw
		}
		if (l[labelAgent] != "" || l[labelRunner] != "") && ct.SizeRw > 0 {
			out.Agents += ct.SizeRw
		}
	}
	claim(selfImage, devices.ImageServer)

	sizes := map[string]int64{}
	var ids []string
	for _, img := range df.Images {
		if slices.Contains(img.RepoTags, c.Image) && c.Image != "" {
			claim(img.ID, devices.ImageDevice)
		}
		if slices.Contains(img.RepoTags, c.SidecarImage) && c.SidecarImage != "" {
			claim(img.ID, devices.ImageServer)
		}
		if slices.ContainsFunc(img.RepoDigests, func(d string) bool { return strings.HasPrefix(d, agentsRepo+"@") }) {
			claim(img.ID, devices.ImageAgents)
		}
		if _, ok := roles[imageKey(img.ID)]; ok && img.Size > 0 {
			if _, dup := sizes[imageKey(img.ID)]; !dup {
				ids = append(ids, imageKey(img.ID))
			}
			sizes[imageKey(img.ID)] = img.Size
		}
	}
	slices.SortFunc(ids, func(a, b string) int {
		if d := slices.Index(devices.ImageRoles, roles[a]) - slices.Index(devices.ImageRoles, roles[b]); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	seen := map[string]bool{}
	perRole := map[devices.ImageRole]int64{}
	for i, id := range ids {
		var layers []layerSize
		ok := false
		if i < maxDiskImages {
			layers, ok = p.layerSizes(ctx, e, id)
		}
		if !ok {
			perRole[roles[id]] += sizes[id]
			continue
		}
		for _, l := range scaleLayers(layers, sizes[id]) {
			if !seen[l.digest] {
				seen[l.digest] = true
				perRole[roles[id]] += l.size
			}
		}
	}

	all := make([]devices.DeviceDisk, 0, len(byDevice))
	for _, d := range byDevice {
		all = append(all, *d)
	}
	out.Devices, out.MoreDevices, out.MoreBytes = devices.CapDevices(all, keep)
	for _, r := range devices.ImageRoles {
		if n, ok := perRole[r]; ok {
			out.Images = append(out.Images, devices.ImageDisk{Role: r, Bytes: n})
		}
	}
	return out, nil
}

type layerSize struct {
	digest string
	size   int64
}

func (p *Provider) layerSizes(ctx context.Context, e *engine, id string) ([]layerSize, bool) {
	var info imageLayers
	if err := e.do(ctx, http.MethodGet, "/images/"+url.PathEscape(id)+"/json", nil, nil, &info); err != nil {
		return nil, false
	}
	var history []historyEntry
	if err := e.do(ctx, http.MethodGet, "/images/"+url.PathEscape(id)+"/history", nil, nil, &history); err != nil {
		return nil, false
	}
	return matchLayers(info.RootFS.Layers, history)
}

func scaleLayers(layers []layerSize, size int64) []layerSize {
	var sum int64
	last := -1
	for i, l := range layers {
		sum += l.size
		if l.size > 0 {
			last = i
		}
	}
	if sum <= 0 || size <= sum {
		return layers
	}
	ratio := float64(size) / float64(sum)
	var given int64
	for i := range layers {
		if i == last {
			layers[i].size = size - given
			continue
		}
		layers[i].size = int64(float64(layers[i].size) * ratio)
		given += layers[i].size
	}
	return layers
}

func matchLayers(layers []string, history []historyEntry) ([]layerSize, bool) {
	if len(layers) == 0 {
		return nil, false
	}
	var all, sized []int64
	for _, h := range slices.Backward(history) {
		n := h.Size
		if n < 0 {
			return nil, false
		}
		all = append(all, n)
		if n > 0 {
			sized = append(sized, n)
		}
	}
	var use []int64
	switch len(layers) {
	case len(all):
		use = all
	case len(sized):
		use = sized
	default:
		return nil, false
	}
	out := make([]layerSize, len(layers))
	for i, l := range layers {
		out[i] = layerSize{digest: l, size: use[i]}
	}
	return out, true
}
