package s3

import (
	"encoding/xml"
	"io"
	"net/http"
	"slices"

	"github.com/popcan-app/popcan/internal/objects"
)

// Refusal is an answer of a storage that is no yes. Its text is that of the error of objects it stands for. Code is one
// of a closed list of Amazon's words, or empty.
type Refusal struct {
	Status int
	Code   string
	is     error
}

func (r *Refusal) Error() string { return r.is.Error() }
func (r *Refusal) Unwrap() error { return r.is }

// Cut says that a body was cut short on its way because its source failed. A storage throws such a body away.
type Cut struct{ Err error }

func (*Cut) Error() string   { return "s3: the body ended before its length" }
func (c *Cut) Unwrap() error { return c.Err }

var codes = map[string]error{
	"NoSuchKey": objects.ErrNotFound, "NoSuchBucket": objects.ErrNotFound, "NoSuchUpload": objects.ErrNotFound, "NoSuchTagSet": objects.ErrNotFound,
	"NoSuchVersion": objects.ErrNotFound, "NotFound": objects.ErrNotFound,
	"PreconditionFailed": objects.ErrCondition, "ConditionalRequestConflict": objects.ErrCondition,
	"AccessDenied": objects.ErrDenied, "InvalidAccessKeyId": objects.ErrDenied, "SignatureDoesNotMatch": objects.ErrDenied,
	"AccountProblem": objects.ErrDenied, "AllAccessDisabled": objects.ErrDenied, "InvalidObjectState": objects.ErrDenied,
	"RequestTimeTooSkewed": objects.ErrClock,
	"NotImplemented":       objects.ErrUnsupported, "MethodNotAllowed": objects.ErrUnsupported,
	"QuotaExceeded": objects.ErrFull, "InsufficientStorage": objects.ErrFull, "XMinioStorageFull": objects.ErrFull, "EntityTooLarge": objects.ErrInvalid,
	"SlowDown": objects.ErrSlow, "ServiceUnavailable": objects.ErrSlow, "TooManyRequests": objects.ErrSlow, "OperationAborted": objects.ErrSlow,
	"BucketAlreadyExists": objects.ErrExists, "BucketAlreadyOwnedByYou": objects.ErrExists,
	"BucketNotEmpty":     objects.ErrInUse,
	"ObjectParentIsFile": objects.ErrInvalid, "ExistingObjectIsDirectory": objects.ErrInvalid, "DirectoryObjectContainsData": objects.ErrInvalid,
	"InvalidPart": objects.ErrInvalid, "InvalidPartOrder": objects.ErrInvalid, "InvalidPartNumber": objects.ErrInvalid, "EntityTooSmall": objects.ErrInvalid,
	"InvalidRange": objects.ErrInvalid, "InvalidArgument": objects.ErrInvalid, "InvalidRequest": objects.ErrInvalid, "InvalidTag": objects.ErrInvalid,
	"KeyTooLongError": objects.ErrInvalid, "KeyTooLong": objects.ErrInvalid, "MalformedXML": objects.ErrInvalid, "InvalidBucketName": objects.ErrInvalid,
	"MetadataTooLarge": objects.ErrInvalid, "BadDigest": objects.ErrInvalid, "InvalidDigest": objects.ErrInvalid, "IncompleteBody": objects.ErrInvalid,
}

func refusal(status int, code string, change bool) *Refusal {
	r := &Refusal{Status: status, Code: code, is: codes[code]}
	if r.is != nil {
		return r
	}
	r.Code = ""
	switch {
	case status == http.StatusNotFound:
		r.is = objects.ErrNotFound
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		r.is = objects.ErrDenied
	case status == http.StatusPreconditionFailed:
		r.is = objects.ErrCondition
	case status == http.StatusTooManyRequests, status == http.StatusServiceUnavailable && !change:
		r.is = objects.ErrSlow
	case status == http.StatusInsufficientStorage:
		r.is = objects.ErrFull
	case status == http.StatusNotImplemented, status == http.StatusMethodNotAllowed:
		r.is = objects.ErrUnsupported
	case status == http.StatusBadRequest, status == http.StatusRequestedRangeNotSatisfiable:
		r.is = objects.ErrInvalid
	case status >= 500 && change:
		r.is = objects.ErrUnclear
	case slices.Contains([]int{http.StatusBadGateway, http.StatusGatewayTimeout}, status):
		r.is = objects.ErrAway
	default:
		r.is = objects.ErrStorage
	}
	return r
}

type failure struct {
	XMLName xml.Name
	Code    string `xml:"Code"`
}

const maxError = 64 << 10

func readError(body io.Reader) string {
	var f failure
	if xml.NewDecoder(io.LimitReader(body, maxError)).Decode(&f) != nil || f.XMLName.Local != "Error" {
		return ""
	}
	for _, r := range f.Code {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return ""
		}
	}
	return f.Code[:min(len(f.Code), 64)]
}
