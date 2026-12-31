package docker

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
)

type fakeContainer struct {
	ID      string
	Name    string
	Image   string
	Config  containerConfig
	Status  string
	Exit    int
	OOM     bool
	Error   string
	Log     string
	IPs     map[string]string
	Archive map[string][]byte
	Soft    string
}

type fakeEngine struct {
	mu                sync.Mutex
	minAPI            string
	versions          map[string]int
	images            map[string]bool
	imageIDs          map[string]string
	published         map[string]string
	dfMissing         bool
	networks          map[string]bool
	internal          map[string]bool
	dns               map[string]bool
	podman            bool
	volumes           map[string]map[string]string
	content           map[string]map[string]string
	containers        map[string]*fakeContainer
	subs              []chan []byte
	failDMAHeap       bool
	failDMAHeapCreate bool
	failCreate        string
	stopping          string
	stuck             string
	started           func(c *fakeContainer)
	carried           map[string][]byte
	copyStatus        int
	failUpdate        bool
	updates           int
	seq               int
	requests          []string
	created           []containerConfig
	imageSize         map[string]int64
	imageLayers       map[string][]string
	imageHistory      map[string][]int64
	sizeRw            map[string]int64
}

func newFakeEngine() *fakeEngine {
	return &fakeEngine{images: map[string]bool{}, imageIDs: map[string]string{}, published: map[string]string{}, networks: map[string]bool{}, internal: map[string]bool{}, dns: map[string]bool{}, volumes: map[string]map[string]string{}, content: map[string]map[string]string{}, containers: map[string]*fakeContainer{}, imageSize: map[string]int64{}, imageLayers: map[string][]string{}, imageHistory: map[string][]int64{}, sizeRw: map[string]int64{}}
}

func (f *fakeEngine) image(name string) (string, bool) {
	if f.images[name] {
		return f.idOf(name), true
	}
	if f.images["sha256:"+name] {
		return "sha256:" + name, true
	}
	return "", false
}

func (f *fakeEngine) idOf(ref string) string {
	if strings.HasPrefix(ref, "sha256:") {
		return ref
	}
	if id, ok := f.imageIDs[ref]; ok {
		return id
	}
	return "sha256:" + fmt.Sprintf("%x", len(ref)) + strings.ReplaceAll(ref, "/", "-")
}

func (f *fakeEngine) names(id string) (tags, digests []string) {
	tags, digests = []string{}, []string{}
	for _, ref := range slices.Sorted(maps.Keys(f.images)) {
		switch {
		case strings.HasPrefix(ref, "sha256:") || f.idOf(ref) != id:
		case strings.Contains(ref, "@"):
			digests = append(digests, ref)
		default:
			tags = append(tags, ref)
		}
	}
	return tags, digests
}

func repoOf(ref string) string {
	repo, _, _ := strings.Cut(ref, "@")
	if i := strings.LastIndex(repo, ":"); i > strings.LastIndex(repo, "/") {
		repo = repo[:i]
	}
	return repo
}

// oneRepo tells what Docker removes by its id without force: at most one tag, with digests of the same repository.
func (f *fakeEngine) oneRepo(id string) bool {
	tags, digests := f.names(id)
	all := slices.Concat(tags, digests)
	return len(tags) <= 1 && !slices.ContainsFunc(all, func(ref string) bool { return repoOf(ref) != repoOf(all[0]) })
}

// untag takes a tag off, with the digests of its repository when that has no other tag, and tells whether the image has a name left.
func (f *fakeEngine) untag(id, tag string) bool {
	delete(f.images, tag)
	same := func(ref string) bool { return repoOf(ref) == repoOf(tag) }
	tags, digests := f.names(id)
	if !slices.ContainsFunc(tags, same) {
		for _, d := range digests {
			if same(d) {
				delete(f.images, d)
			}
		}
	}
	tags, digests = f.names(id)
	return len(tags)+len(digests) > 0
}

func (f *fakeEngine) usesImage(id string) bool {
	for _, c := range f.containers {
		if c.Image == id || f.idOf(c.Image) == id {
			return true
		}
	}
	return false
}

func (f *fakeEngine) removeImage(id string) {
	for ref := range f.images {
		if ref == id || f.idOf(ref) == id {
			delete(f.images, ref)
		}
	}
}

// prune is what "docker image prune" does: an image pulled by digest alone has no tag and goes.
func (f *fakeEngine) prune() {
	for ref := range maps.Clone(f.images) {
		id := f.idOf(ref)
		if tags, _ := f.names(id); len(tags) == 0 && !f.usesImage(id) {
			f.removeImage(id)
		}
	}
}

func (f *fakeEngine) emit(c *fakeContainer, action string) {
	attrs := maps.Clone(c.Config.Labels)
	attrs["name"] = c.Name
	b, _ := json.Marshal(map[string]any{"Type": "container", "Action": action, "Actor": map[string]any{"ID": c.ID, "Attributes": attrs}})
	for _, s := range f.subs {
		select {
		case s <- b:
		default:
		}
	}
}

func (f *fakeEngine) inUse(vol string) bool {
	for _, c := range f.containers {
		for _, m := range c.Config.HostConfig.Mounts {
			if m.Source == vol {
				return true
			}
		}
	}
	return false
}

func (f *fakeEngine) labelMatch(labels map[string]string, q url.Values) bool {
	var fl map[string][]string
	_ = json.Unmarshal([]byte(q.Get("filters")), &fl)
	for _, l := range fl["label"] {
		k, v, hasV := strings.Cut(l, "=")
		got, ok := labels[k]
		if !ok || (hasV && got != v) {
			return false
		}
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"message": msg})
}

func (f *fakeEngine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/version" {
		v := map[string]any{"ApiVersion": "1.52", "MinAPIVersion": f.minAPI}
		if f.podman {
			v["Components"] = []map[string]string{{"Name": "Podman Engine"}}
		}
		writeJSON(w, 200, v)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/libpod/") {
		fail(w, 404, "page not found")
		return
	}
	if p, ok := strings.CutPrefix(r.URL.Path, "/v4.0.0/libpod/"); ok {
		if !f.podman {
			fail(w, 400, "client version 4.0.0 is too new")
			return
		}
		f.libpod(w, r, "/libpod/"+p)
		return
	}
	version, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	path = "/" + path
	if strings.HasPrefix(path, "/libpod/") {
		if f.podman {
			fail(w, 400, "given version is not supported")
		} else {
			fail(w, 404, "page not found")
		}
		return
	}
	f.mu.Lock()
	if f.versions == nil {
		f.versions = map[string]int{}
	}
	f.versions[version]++
	f.mu.Unlock()
	q := r.URL.Query()
	if path == "/events" {
		f.events(w, r)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+path)
	switch {
	case strings.HasPrefix(path, "/images/") && r.Method == http.MethodDelete:
		if q.Get("force") != "" {
			fail(w, 500, "test: an image is removed by force")
			return
		}
		id, ok := f.image(strings.TrimPrefix(path, "/images/"))
		if !ok {
			fail(w, 404, "no such image")
			return
		}
		if f.usesImage(id) {
			fail(w, 409, "image is being used by a container")
			return
		}
		name := strings.TrimPrefix(path, "/images/")
		if tags, _ := f.names(id); slices.Contains(tags, name) {
			if f.untag(id, name) {
				writeJSON(w, 200, []map[string]string{{"Untagged": name}})
				return
			}
		} else if !f.oneRepo(id) {
			fail(w, 409, "image is referenced in multiple repositories")
			return
		}
		f.removeImage(id)
		writeJSON(w, 200, []map[string]string{{"Deleted": id}})
	case strings.HasPrefix(path, "/images/") && strings.HasSuffix(path, "/tag"):
		id, ok := f.image(strings.TrimSuffix(strings.TrimPrefix(path, "/images/"), "/tag"))
		if !ok {
			fail(w, 404, "no such image")
			return
		}
		ref := q.Get("repo") + ":" + q.Get("tag")
		f.images[ref], f.imageIDs[ref] = true, id
		w.WriteHeader(http.StatusCreated)
	case path == "/images/json":
		out := []map[string]any{}
		for _, id := range slices.Sorted(maps.Keys(f.images)) {
			if strings.HasPrefix(id, "sha256:") {
				tags, digests := f.names(id)
				out = append(out, map[string]any{"Id": id, "RepoTags": tags, "RepoDigests": digests})
			}
		}
		writeJSON(w, 200, out)
	case strings.HasPrefix(path, "/images/") && strings.HasSuffix(path, "/json"):
		id, ok := f.image(strings.TrimSuffix(strings.TrimPrefix(path, "/images/"), "/json"))
		if !ok {
			fail(w, 404, "no such image")
			return
		}
		tags, digests := f.names(id)
		writeJSON(w, 200, map[string]any{"Id": id, "RepoTags": tags, "RepoDigests": digests, "RootFS": map[string]any{"Layers": f.imageLayers[id]}})
	case strings.HasPrefix(path, "/images/") && strings.HasSuffix(path, "/history"):
		id, ok := f.image(strings.TrimSuffix(strings.TrimPrefix(path, "/images/"), "/history"))
		if !ok {
			fail(w, 404, "no such image")
			return
		}
		out := []map[string]int64{}
		for _, n := range f.imageHistory[id] {
			out = append(out, map[string]int64{"Size": n})
		}
		writeJSON(w, 200, out)
	case path == "/images/create":
		ref := q.Get("fromImage")
		if strings.Contains(ref, "missing") {
			_, _ = io.WriteString(w, `{"status":"pulling"}`+"\n"+`{"error":"manifest unknown"}`+"\n")
			return
		}
		f.images[ref] = true
		f.images[f.idOf(ref)] = true
		if id, ok := f.published[ref]; ok {
			f.imageIDs[ref] = id
			f.images[id] = true
		}
		_, _ = io.WriteString(w, `{"status":"done"}`+"\n")
	case path == "/system/df":
		vols := []map[string]any{}
		if !f.dfMissing {
			for _, n := range slices.Sorted(maps.Keys(f.volumes)) {
				vols = append(vols, map[string]any{"Name": n, "Labels": f.volumes[n], "UsageData": map[string]int64{"Size": int64(len(f.content[n])) * 1024}})
			}
		}
		imgs := []map[string]any{}
		for _, id := range slices.Sorted(maps.Keys(f.imageSize)) {
			tags, digests := f.names(id)
			imgs = append(imgs, map[string]any{"Id": id, "RepoTags": tags, "RepoDigests": digests, "Size": f.imageSize[id]})
		}
		cts := []map[string]any{}
		for _, n := range slices.Sorted(maps.Keys(f.containers)) {
			c := f.containers[n]
			cts = append(cts, map[string]any{"Id": c.ID, "Names": []string{"/" + c.Name}, "ImageID": c.Image, "Labels": c.Config.Labels, "SizeRw": f.sizeRw[c.Name]})
		}
		writeJSON(w, 200, map[string]any{"Volumes": vols, "Images": imgs, "Containers": cts})
	case path == "/networks/create":
		var b struct {
			Name     string
			Internal bool
		}
		_ = json.NewDecoder(r.Body).Decode(&b)
		f.networks[b.Name] = true
		f.internal[b.Name] = b.Internal
		f.dns[b.Name] = true
		writeJSON(w, 201, map[string]string{"Id": b.Name})
	case strings.HasPrefix(path, "/networks/") && strings.HasSuffix(path, "/connect"):
		n := strings.TrimSuffix(strings.TrimPrefix(path, "/networks/"), "/connect")
		var b struct {
			Container      string
			EndpointConfig struct{ IPAMConfig struct{ IPv4Address string } }
		}
		_ = json.NewDecoder(r.Body).Decode(&b)
		c := f.containers[b.Container]
		if !f.networks[n] || c == nil {
			fail(w, 404, "no such network or container")
			return
		}
		if _, joined := c.IPs[n]; joined {
			fail(w, 403, "network is already connected")
			return
		}
		f.seq++
		c.IPs[n] = fmt.Sprintf("172.30.0.%d", f.seq)
		if want := b.EndpointConfig.IPAMConfig.IPv4Address; want != "" {
			for _, other := range f.containers {
				if other != c && other.IPs[n] == want {
					c.IPs[n] = ""
					fail(w, 500, "the address is taken")
					return
				}
			}
			c.IPs[n] = want
		}
		w.WriteHeader(http.StatusOK)
	case strings.HasPrefix(path, "/networks/") && strings.HasSuffix(path, "/disconnect"):
		var b struct{ Container string }
		_ = json.NewDecoder(r.Body).Decode(&b)
		if c := f.containers[b.Container]; c != nil {
			delete(c.IPs, strings.TrimSuffix(strings.TrimPrefix(path, "/networks/"), "/disconnect"))
		}
		fail(w, 500, "Podman says so although it left")
	case strings.HasPrefix(path, "/networks/"):
		if !f.networks[strings.TrimPrefix(path, "/networks/")] {
			fail(w, 404, "no such network")
			return
		}
		writeJSON(w, 200, map[string]any{"IPAM": map[string]any{"Config": []map[string]string{{"Subnet": "172.30.0.0/24", "Gateway": "172.30.0.1"}}}})
	case path == "/volumes/create":
		var b struct {
			Name   string
			Labels map[string]string
		}
		_ = json.NewDecoder(r.Body).Decode(&b)
		if _, ok := f.volumes[b.Name]; !ok {
			f.volumes[b.Name] = b.Labels
			f.content[b.Name] = map[string]string{}
		}
		writeJSON(w, 201, map[string]string{"Name": b.Name})
	case path == "/volumes" && r.Method == http.MethodGet:
		out := []volumeInfo{}
		for _, n := range slices.Sorted(maps.Keys(f.volumes)) {
			if f.labelMatch(f.volumes[n], q) {
				out = append(out, volumeInfo{Name: n, Labels: f.volumes[n]})
			}
		}
		writeJSON(w, 200, map[string]any{"Volumes": out})
	case strings.HasPrefix(path, "/volumes/") && r.Method == http.MethodGet:
		n := strings.TrimPrefix(path, "/volumes/")
		if _, ok := f.volumes[n]; !ok {
			fail(w, 404, "no such volume")
			return
		}
		writeJSON(w, 200, volumeInfo{Name: n, Labels: f.volumes[n]})
	case strings.HasPrefix(path, "/volumes/") && r.Method == http.MethodDelete:
		n := strings.TrimPrefix(path, "/volumes/")
		if _, ok := f.volumes[n]; !ok {
			fail(w, 404, "no such volume")
			return
		}
		if f.inUse(n) {
			fail(w, 409, "volume in use")
			return
		}
		delete(f.volumes, n)
		delete(f.content, n)
		w.WriteHeader(http.StatusNoContent)
	case path == "/containers/create":
		name := q.Get("name")
		if _, ok := f.containers[name]; ok {
			fail(w, 409, "name in use")
			return
		}
		var cc containerConfig
		_ = json.NewDecoder(r.Body).Decode(&cc)
		f.created = append(f.created, cc)
		if f.failCreate != "" && strings.HasSuffix(name, f.failCreate) {
			fail(w, 500, "test: create refused")
			return
		}
		if f.failDMAHeapCreate && slices.ContainsFunc(cc.HostConfig.Devices, func(d deviceMapping) bool { return strings.Contains(d.PathOnHost, "dma_heap") }) {
			fail(w, 400, `error inspecting "/dev/dma_heap/system": no such file or directory`)
			return
		}
		if !f.images[cc.Image] {
			fail(w, 404, "no such image")
			return
		}
		for _, m := range cc.HostConfig.Mounts {
			if _, ok := f.volumes[m.Source]; !ok {
				f.volumes[m.Source] = map[string]string{}
				f.content[m.Source] = map[string]string{}
			}
		}
		f.seq++
		f.containers[name] = &fakeContainer{ID: fmt.Sprintf("c%d", f.seq), Name: name, Image: f.idOf(cc.Image), Config: cc, Status: "created", IPs: map[string]string{}, Archive: maps.Clone(f.carried)}
		if f.carried == nil {
			f.containers[name].Archive = map[string][]byte{}
		}
		if nm := cc.HostConfig.NetworkMode; f.networks[nm] {
			f.containers[name].IPs[nm] = fmt.Sprintf("172.30.0.%d", f.seq)
		}
		writeJSON(w, 201, map[string]string{"Id": name})
	case path == "/containers/json":
		out := []map[string]any{}
		for _, n := range slices.Sorted(maps.Keys(f.containers)) {
			c := f.containers[n]
			if f.labelMatch(c.Config.Labels, q) && (q.Get("all") == "1" || c.Status == "running") {
				out = append(out, map[string]any{"Id": c.ID, "Labels": c.Config.Labels})
			}
		}
		writeJSON(w, 200, out)
	case strings.HasPrefix(path, "/containers/"):
		rest := strings.TrimPrefix(path, "/containers/")
		name, op, _ := strings.Cut(rest, "/")
		c := f.containers[name]
		if c == nil {
			fail(w, 404, "no such container")
			return
		}
		f.container(w, r, c, op)
	default:
		fail(w, 500, "test: unhandled "+r.Method+" "+path)
	}
}

func (f *fakeEngine) container(w http.ResponseWriter, r *http.Request, c *fakeContainer, op string) {
	switch op {
	case "json":
		var ci containerInfo
		ci.ID, ci.Name, ci.ImageID = c.ID, "/"+c.Name, c.Image
		ci.State.Status, ci.State.Running, ci.State.ExitCode = c.Status, c.Status == "running", c.Exit
		ci.State.OOMKilled, ci.State.Error = c.OOM, c.Error
		ci.Config.Image, ci.Config.Env, ci.Config.Labels = c.Config.Image, c.Config.Env, c.Config.Labels
		ci.HostConfig.NanoCpus, ci.HostConfig.Memory = c.Config.HostConfig.NanoCpus, c.Config.HostConfig.Memory
		ci.HostConfig.PidsLimit = c.Config.HostConfig.PidsLimit
		ci.HostConfig.MemorySwap = c.Config.HostConfig.MemorySwap
		ci.HostConfig.DeviceCgroupRules = c.Config.HostConfig.DeviceCgroupRules
		b, _ := json.Marshal(ci)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		nets := map[string]any{}
		for n, ip := range c.IPs {
			nets[n] = map[string]string{"IPAddress": ip}
		}
		m["NetworkSettings"] = map[string]any{"Networks": nets}
		writeJSON(w, 200, m)
	case "start":
		if c.Status == "running" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		if f.stopping != "" && c.Name == f.stopping {
			fail(w, 500, "container "+c.ID+" must be in Created or Stopped state to be started: container state improper")
			return
		}
		if f.failDMAHeap && slices.ContainsFunc(c.Config.HostConfig.Devices, func(d deviceMapping) bool { return strings.Contains(d.PathOnHost, "dma_heap") }) {
			fail(w, 500, `error gathering device information while adding custom device "/dev/dma_heap/system": no such file or directory`)
			return
		}
		if c.Config.Labels[labelRole] == roleAndroid && !slices.ContainsFunc(slices.Collect(maps.Keys(c.IPs)), func(n string) bool { return !f.internal[n] }) {
			fail(w, 500, "test: devices need a routable network for egress")
			return
		}
		if target, ok := strings.CutPrefix(c.Config.HostConfig.NetworkMode, "container:"); ok {
			if t := f.containers[target]; t == nil || t.Status != "running" {
				fail(w, 409, "cannot join network of a non running container")
				return
			}
		}
		if c.Config.Labels[labelRole] == roleHelper && len(c.Config.HostConfig.Mounts) == 1 {
			c.Status = "exited"
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if c.Config.Labels[labelRole] == roleHelper {
			from, to := c.Config.HostConfig.Mounts[0].Source, c.Config.HostConfig.Mounts[1].Source
			if slices.Contains(c.Config.Cmd, "-clean") {
				f.content[to] = map[string]string{}
			}
			maps.Copy(f.content[to], f.content[from])
			c.Status, c.Exit = "exited", f.copyStatus
			w.WriteHeader(http.StatusNoContent)
			return
		}
		c.Status = "running"
		if f.started != nil {
			f.started(c)
		}
		f.emit(c, "start")
		w.WriteHeader(http.StatusNoContent)
	case "restart":
		c.Status = "running"
		f.emit(c, "restart")
		w.WriteHeader(http.StatusNoContent)
	case "stop":
		if f.stuck != "" && c.Name == f.stuck {
			fail(w, 500, "container "+c.ID+" does not stop")
			return
		}
		if c.Status != "running" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		c.Status, c.Exit = "exited", 137
		f.emit(c, "die")
		w.WriteHeader(http.StatusNoContent)
	case "logs":
		_, _ = io.WriteString(w, c.Log)
	case "wait":
		writeJSON(w, 200, map[string]int{"StatusCode": c.Exit})
	case "update":
		if f.failUpdate {
			fail(w, 500, "test: update")
			return
		}
		hc := &c.Config.HostConfig
		var nano, quota, period int64
		_ = json.NewDecoder(r.Body).Decode(&struct{ NanoCpus, CpuQuota, CpuPeriod, Memory, MemorySwap, PidsLimit *int64 }{&nano, &quota, &period, &hc.Memory, &hc.MemorySwap, &hc.PidsLimit})
		if f.podman && period > 0 {
			hc.NanoCpus = quota * 1e9 / period
		} else if !f.podman && nano > 0 {
			hc.NanoCpus = nano
		}
		f.updates++
		writeJSON(w, 200, map[string]any{})
	case "archive":
		if b, ok := c.Archive[r.URL.Query().Get("path")]; ok && r.Method == http.MethodGet {
			_, _ = w.Write(b)
			return
		}
		if r.Method == http.MethodGet {
			fail(w, http.StatusNotFound, "no such file")
			return
		}
		if r.Method != http.MethodPut {
			fail(w, 500, "test: archive method")
			return
		}
		b, _ := io.ReadAll(r.Body)
		c.Archive[r.URL.Query().Get("path")] = b
		w.WriteHeader(http.StatusOK)
	case "":
		if r.Method != http.MethodDelete {
			fail(w, 500, "test: container method")
			return
		}
		if c.Status == "running" && r.URL.Query().Get("force") != "1" {
			fail(w, 409, "running")
			return
		}
		if r.URL.Query().Get("v") != "1" {
			fail(w, 500, "test: removal leaves anonymous volumes behind")
			return
		}
		f.emit(c, "destroy")
		delete(f.containers, c.Name)
		w.WriteHeader(http.StatusNoContent)
	default:
		fail(w, 500, "test: unhandled container op "+op)
	}
}

func (f *fakeEngine) events(w http.ResponseWriter, r *http.Request) {
	ch := make(chan []byte, 64)
	f.mu.Lock()
	f.subs = append(f.subs, ch)
	f.mu.Unlock()
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	if fl != nil {
		fl.Flush()
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-ch:
			_, _ = w.Write(append(b, '\n'))
			if fl != nil {
				fl.Flush()
			}
		}
	}
}

func untar(t *testing.T, b []byte) map[string]*tar.Header {
	t.Helper()
	out := map[string]*tar.Header{}
	tr := tar.NewReader(bytes.NewReader(b))
	for {
		h, err := tr.Next()
		if err != nil {
			return out
		}
		data, _ := io.ReadAll(tr)
		h.Linkname = string(data)
		out[h.Name] = h
	}
}

func startFake(t *testing.T) (*fakeEngine, *httptest.Server) {
	t.Helper()
	f := newFakeEngine()
	hs := httptest.NewServer(f)
	t.Cleanup(hs.Close)
	return f, hs
}

func (f *fakeEngine) libpod(w http.ResponseWriter, r *http.Request, path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+path)
	if name, ok := strings.CutSuffix(strings.TrimPrefix(path, "/libpod/containers/"), "/update"); ok && f.podman && f.containers[name] != nil {
		var b struct {
			Unified map[string]string `json:"unified"`
		}
		_ = json.NewDecoder(r.Body).Decode(&b)
		f.containers[name].Soft = b.Unified["memory.high"]
		writeJSON(w, 201, map[string]string{"Id": name})
		return
	}
	if path != "/libpod/networks/create" || r.Method != http.MethodPost {
		fail(w, 404, "page not found")
		return
	}
	if !f.podman {
		fail(w, 404, "page not found")
		return
	}
	var b struct {
		Name     string `json:"name"`
		Internal bool   `json:"internal"`
		DNS      bool   `json:"dns_enabled"`
	}
	_ = json.NewDecoder(r.Body).Decode(&b)
	if f.networks[b.Name] {
		fail(w, 409, "network already exists")
		return
	}
	f.networks[b.Name] = true
	f.internal[b.Name] = b.Internal
	f.dns[b.Name] = b.DNS
	writeJSON(w, 200, map[string]string{"name": b.Name})
}
