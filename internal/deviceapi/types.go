package deviceapi

import "slices"

type Display struct {
	ID     int    `json:"id"`
	Name   string `json:"name,omitempty"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	DPI    int    `json:"dpi"`
	State  int    `json:"state,omitempty"`
	Popcan bool   `json:"popcan"`
}

type DisplaySpec struct {
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	DPI         int    `json:"dpi,omitempty"`
	Name        string `json:"name,omitempty"`
	Decorations bool   `json:"decorations,omitempty"`
}

type Frame struct {
	ID     int    `json:"id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	PNG    []byte `json:"png"`
}

type Swipe struct {
	Display int  `json:"display"`
	X1      int  `json:"x1"`
	Y1      int  `json:"y1"`
	X2      int  `json:"x2"`
	Y2      int  `json:"y2"`
	MS      int  `json:"ms,omitempty"`
	Wait    bool `json:"wait"`
}

type Pointer struct {
	ID int `json:"id"`
	X  int `json:"x"`
	Y  int `json:"y"`
}

type TouchEvent struct {
	Type     string    `json:"type" enum:"down,move,up,cancel"`
	Pointers []Pointer `json:"pointers" maxItems:"10"`
	Pointer  *int      `json:"pointer,omitempty"`
	DelayMS  int       `json:"delayMs,omitempty" minimum:"0" maximum:"60000"`
}

type Node struct {
	Ref           string `json:"ref"`
	Role          string `json:"role,omitempty"`
	Class         string `json:"class,omitempty"`
	Name          string `json:"name,omitempty"`
	Text          string `json:"text,omitempty"`
	ID            string `json:"id,omitempty"`
	Package       string `json:"package,omitempty"`
	Bounds        []int  `json:"bounds,omitempty"`
	Desc          string `json:"desc,omitempty"`
	Hint          string `json:"hint,omitempty"`
	Clickable     bool   `json:"clickable,omitempty"`
	LongClickable bool   `json:"longClickable,omitempty"`
	Checked       *bool  `json:"checked,omitempty"`
	Enabled       *bool  `json:"enabled,omitempty"`
	Visible       *bool  `json:"visible,omitempty"`
	Focused       bool   `json:"focused,omitempty"`
	Selected      bool   `json:"selected,omitempty"`
	Scrollable    bool   `json:"scrollable,omitempty"`
	Editable      bool   `json:"editable,omitempty"`
	Password      bool   `json:"password,omitempty"`
	// Sensitive: the app keeps it from everything but accessibility tools; an agent's call gets no content.
	Sensitive bool   `json:"sensitive,omitempty"`
	Children  []Node `json:"children,omitempty"`
}

type Window struct {
	WindowID int    `json:"windowId"`
	Display  int    `json:"display"`
	Type     string `json:"type,omitempty"`
	Layer    int    `json:"layer"`
	Bounds   []int  `json:"bounds,omitempty"`
	Title    string `json:"title,omitempty"`
	Package  string `json:"package,omitempty"`
	Focused  bool   `json:"focused,omitempty"`
	Active   bool   `json:"active,omitempty"`
	Nodes    []Node `json:"nodes"`
}

type Tree struct {
	Windows   []Window `json:"windows"`
	Truncated bool     `json:"truncated"`
	// Moving: something was scrolling, so places may be out of date.
	Moving bool `json:"moving,omitempty"`
}

type Selector struct {
	Role        string    `json:"role,omitempty" maxLength:"64"`
	Name        string    `json:"name,omitempty" maxLength:"512"`
	Text        string    `json:"text,omitempty" maxLength:"512"`
	Desc        string    `json:"desc,omitempty" maxLength:"512"`
	ID          string    `json:"id,omitempty" maxLength:"256"`
	Class       string    `json:"class,omitempty" maxLength:"256"`
	Package     string    `json:"package,omitempty" maxLength:"256"`
	Clickable   *bool     `json:"clickable,omitempty"`
	Checked     *bool     `json:"checked,omitempty"`
	Editable    *bool     `json:"editable,omitempty"`
	Display     *int      `json:"display,omitempty"`
	Index       *int      `json:"index,omitempty" minimum:"0" maximum:"1000"`
	Exact       bool      `json:"exact,omitempty"`
	VisibleOnly *bool     `json:"visibleOnly,omitempty"`
	MaxDistance int       `json:"maxDistance,omitempty" minimum:"0" maximum:"100000"`
	Has         *Selector `json:"has,omitempty"`
	Inside      *Selector `json:"inside,omitempty"`
	Near        *Selector `json:"near,omitempty"`
	Above       *Selector `json:"above,omitempty"`
	Below       *Selector `json:"below,omitempty"`
	LeftOf      *Selector `json:"leftOf,omitempty"`
	RightOf     *Selector `json:"rightOf,omitempty"`
}

type ActRequest struct {
	Selector
	Ref       string `json:"ref,omitempty" maxLength:"256"`
	Action    string `json:"action,omitempty" enum:"click,longClick,tap,setText,clear,focus,showOnScreen,scrollForward,scrollBackward"`
	Value     string `json:"value,omitempty" maxLength:"65536"`
	TimeoutMS int    `json:"timeoutMs,omitempty" minimum:"0" maximum:"60000"`
}

type ActResult struct {
	Ref string `json:"ref"`
	Via string `json:"via"`
}

type App struct {
	Package  string `json:"package"`
	Activity string `json:"activity,omitempty"`
	Label    string `json:"label"`
	System   bool   `json:"system"`
	Hidden   bool   `json:"hidden,omitempty"`
	Running  bool   `json:"running,omitempty"`
}

// LaunchRequest starts an app, or with URI an intent with that data (feature launchUri):
// a http or https VIEW without Package opens the display's Chromium window.
type LaunchRequest struct {
	Display  int    `json:"display"`
	Package  string `json:"package,omitempty"`
	User     int    `json:"user,omitempty"`
	Activity string `json:"activity,omitempty"`
	NewTask  bool   `json:"newTask,omitempty"`
	URL      string `json:"url,omitempty"`
	URI      string `json:"uri,omitempty"`
	Action   string `json:"action,omitempty"`
	Type     string `json:"type,omitempty"`
}

type Task struct {
	TaskID    int    `json:"taskId"`
	Display   int    `json:"display"`
	User      int    `json:"user,omitempty"`
	Package   string `json:"package,omitempty"`
	Component string `json:"component,omitempty"`
	Top       string `json:"top,omitempty"`
}

// Foreground is the task in front on display: the device lists tasks most recent first.
func Foreground(tasks []Task, display int) (Task, bool) {
	for _, t := range tasks {
		if t.Display == display {
			return t, true
		}
	}
	return Task{}, false
}

type Package struct {
	Package      string   `json:"package"`
	VersionName  string   `json:"versionName,omitempty"`
	VersionCode  int64    `json:"versionCode"`
	Splits       []string `json:"splits,omitempty"`
	Installer    string   `json:"installer,omitempty"`
	System       bool     `json:"system"`
	Enabled      bool     `json:"enabled"`
	FirstInstall int64    `json:"firstInstall"`
	LastUpdate   int64    `json:"lastUpdate"`
	Signers      []string `json:"signers,omitempty" doc:"SHA-256 digests of the signing certificates, lower-case hex"`
	Lineage      []string `json:"signerLineage,omitempty" doc:"Earlier certificates of the same signer, when it rotated its key"`
	Users        []int    `json:"users,omitempty" doc:"The Android profiles that have the app, 0 for the main one; missing when only the main one was asked for"`
}

// In says whether an Android profile has the app.
func (p Package) In(user int) bool {
	return len(p.Users) == 0 && user == 0 || slices.Contains(p.Users, user)
}

type PackageInfo struct {
	Package     string            `json:"package"`
	Label       string            `json:"label,omitempty"`
	Format      string            `json:"format,omitempty"`
	VersionCode int64             `json:"versionCode"`
	VersionName string            `json:"versionName,omitempty"`
	MinSDK      int               `json:"minSdk,omitempty"`
	TargetSDK   int               `json:"targetSdk,omitempty"`
	ABIs        []string          `json:"abis,omitempty"`
	Permissions []string          `json:"permissions,omitempty"`
	Bytes       int64             `json:"bytes,omitempty"`
	Signers     []string          `json:"signers,omitempty"`
	Installed   *PackageInstalled `json:"installed,omitempty"`
	Problems    []PackageProblem  `json:"problems,omitempty"`
}

type PackageInstalled struct {
	VersionCode    int64  `json:"versionCode"`
	VersionName    string `json:"versionName,omitempty"`
	SignatureMatch *bool  `json:"signatureMatch,omitempty"`
}

type PackageProblem struct {
	Code string `json:"code"`
}

type InstallRequest struct {
	Uploads   []string `json:"uploads"`
	Splits    string   `json:"splits,omitempty"`
	Replace   *bool    `json:"replace,omitempty"`
	Grant     *bool    `json:"grant,omitempty"`
	Downgrade bool     `json:"downgrade,omitempty"`
}

type UploadEntry struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Size      int64  `json:"size"`
	Complete  bool   `json:"complete"`
	Busy      bool   `json:"busy"`
	ExpiresAt int64  `json:"expiresAt,omitempty"`
}

type PackageOutcome struct {
	ID          string `json:"id"`
	Package     string `json:"package,omitempty"`
	VersionCode int64  `json:"versionCode,omitempty"`
	VersionName string `json:"versionName,omitempty"`
	Code        string `json:"code,omitempty"`
	Installed   bool   `json:"installed,omitempty"`
}

type NotificationInput struct {
	Key      string `json:"key"`
	Label    string `json:"label,omitempty"`
	FreeForm bool   `json:"freeForm,omitempty"`
}

type NotificationAction struct {
	Index  int                 `json:"index"`
	Title  string              `json:"title"`
	Inputs []NotificationInput `json:"inputs,omitempty"`
}

type NotificationMessage struct {
	Time   int64  `json:"time,omitempty"`
	Sender string `json:"sender,omitempty"`
	Text   string `json:"text,omitempty"`
}

type Notification struct {
	Key               string                `json:"key"`
	Package           string                `json:"package"`
	User              int                   `json:"user,omitempty" doc:"The Android profile whose copy of the app posted it; absent for the main one and on images that do not tell"`
	AppLabel          string                `json:"appLabel,omitempty"`
	ID                int                   `json:"id"`
	PostTime          int64                 `json:"postTime"`
	Category          string                `json:"category,omitempty"`
	Importance        int                   `json:"importance,omitempty" doc:"Android's importance: 4 is high (heads-up), 5 urgent"`
	FullScreen        bool                  `json:"fullScreen,omitempty" doc:"It opens a screen of its own, as calls and alarms do"`
	Ongoing           bool                  `json:"ongoing,omitempty"`
	Clearable         bool                  `json:"clearable,omitempty"`
	Color             string                `json:"color,omitempty"`
	Title             string                `json:"title,omitempty"`
	Text              string                `json:"text,omitempty"`
	BigText           string                `json:"bigText,omitempty"`
	SubText           string                `json:"subText,omitempty"`
	HasContentIntent  bool                  `json:"hasContentIntent,omitempty"`
	Actions           []NotificationAction  `json:"actions,omitempty"`
	Messages          []NotificationMessage `json:"messages,omitempty"`
	ConversationTitle string                `json:"conversationTitle,omitempty"`
}

type Location struct {
	Latitude  float64  `json:"latitude" minimum:"-90" maximum:"90"`
	Longitude float64  `json:"longitude" minimum:"-180" maximum:"180"`
	Accuracy  float64  `json:"accuracy,omitempty" minimum:"0"`
	Altitude  *float64 `json:"altitude,omitempty"`
	Speed     *float64 `json:"speed,omitempty"`
	Bearing   *float64 `json:"bearing,omitempty"`
}

type BatteryState struct {
	Level   *int   `json:"level,omitempty" doc:"Percent; absent while nobody has set it, so it is not known"`
	Plugged string `json:"plugged,omitempty"`
}

type DeviceState struct {
	Ready    *bool         `json:"ready,omitempty"`
	Location *Location     `json:"location,omitempty"`
	Battery  *BatteryState `json:"battery,omitempty"`
	Rotation Rotation      `json:"rotation,omitempty"`
	Locales  string        `json:"locales,omitempty"`
	Timezone string        `json:"timezone,omitempty"`
	Hour24   bool          `json:"hour24"`
	Dark     bool          `json:"dark"`
	Accent   string        `json:"accent,omitempty"`
	Style    string        `json:"style,omitempty"`
	Airplane bool          `json:"airplane"`
	Wifi     bool          `json:"wifi"`
}

type Battery struct {
	Level     *int   `json:"level,omitempty" minimum:"0" maximum:"100"`
	Plugged   string `json:"plugged,omitempty" enum:"none,ac,usb,wireless"`
	Charging  *bool  `json:"charging,omitempty"`
	PowerSave *bool  `json:"powerSave,omitempty"`
}

type Theme struct {
	Dark   *bool   `json:"dark,omitempty"`
	Accent *string `json:"accent,omitempty" pattern:"^#[0-9A-Fa-f]{6}$"`
	Style  string  `json:"style,omitempty" enum:"TONAL_SPOT,VIBRANT,EXPRESSIVE,SPRITZ,RAINBOW,FRUIT_SALAD,CONTENT,MONOCHROMATIC,NEUTRAL"`
}

type Sensor struct {
	Sensor   string    `json:"sensor"`
	Active   bool      `json:"active"`
	PeriodUS int64     `json:"periodUs"`
	Values   []float64 `json:"values"`
}

type Camera struct {
	Camera string `json:"camera"`
	Open   bool   `json:"open"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	FPS    int    `json:"fps,omitempty"`
	Source string `json:"source"`
}

type BrowserWindow struct {
	Display int    `json:"display"`
	TaskID  int    `json:"taskId"`
	Created bool   `json:"created,omitempty"`
	Routed  bool   `json:"routed,omitempty"`
	Session string `json:"session,omitempty"`
}
