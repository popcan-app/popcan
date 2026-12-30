package gate

import (
	"errors"
	"net/http"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/s3"
)

// fault is an answer that is no yes, in Amazon's words and never in those of a storage.
type fault struct {
	status int
	code   string
	text   string
}

func (f *fault) Error() string { return "gate: " + f.code }

var (
	errDenied      = &fault{http.StatusForbidden, "AccessDenied", "This key has no right to do this."}
	errKey         = &fault{http.StatusForbidden, "InvalidAccessKeyId", "There is no such key."}
	errSignature   = &fault{http.StatusForbidden, "SignatureDoesNotMatch", "The signature is not the one of this request."}
	errSkewed      = &fault{http.StatusForbidden, "RequestTimeTooSkewed", "The clocks differ by more than 15 minutes."}
	errExpired     = &fault{http.StatusForbidden, "AccessDenied", "This address has expired."}
	errAuth        = &fault{http.StatusBadRequest, "AuthorizationHeaderMalformed", "The signature cannot be read. The region is us-east-1."}
	errAuthQuery   = &fault{http.StatusBadRequest, "AuthorizationQueryParametersError", "The signature in the address cannot be read. The region is us-east-1."}
	errAnonymous   = &fault{http.StatusForbidden, "AccessDenied", "The request is not signed."}
	errToken       = &fault{http.StatusBadRequest, "InvalidToken", "Keys for a while are not offered here."}
	errNoHash      = &fault{http.StatusBadRequest, "InvalidRequest", "The header x-amz-content-sha256 is missing or wrong."}
	errHash        = &fault{http.StatusBadRequest, "XAmzContentSHA256Mismatch", "The body is not the one that was signed."}
	errDigest      = &fault{http.StatusBadRequest, "BadDigest", "The body does not have the checksum that was sent with it."}
	errDigestForm  = &fault{http.StatusBadRequest, "InvalidDigest", "The checksum cannot be read."}
	errBody        = &fault{http.StatusBadRequest, "IncompleteBody", "The body does not have the length or form it said."}
	errLength      = &fault{http.StatusLengthRequired, "MissingContentLength", "The length of the body is missing."}
	errXML         = &fault{http.StatusBadRequest, "MalformedXML", "The body is not the XML that belongs here."}
	errArgument    = &fault{http.StatusBadRequest, "InvalidArgument", "A value of the request cannot be used."}
	errName        = &fault{http.StatusBadRequest, "InvalidArgument", "Files cannot have this name."}
	errNameLong    = &fault{http.StatusBadRequest, "KeyTooLongError", "The name is longer than 1024 bytes."}
	errAddress     = &fault{http.StatusBadRequest, "InvalidURI", "The address cannot be read."}
	errUnsupported = &fault{http.StatusNotImplemented, "NotImplemented", "Popcan or the storage of this bucket cannot do this."}
	errBusy        = &fault{http.StatusServiceUnavailable, "SlowDown", "Too much is going on. Try again."}
	errAway        = &fault{http.StatusServiceUnavailable, "ServiceUnavailable", "The storage of this bucket does not answer. Try again."}
	errClosed      = &fault{http.StatusServiceUnavailable, "ServiceUnavailable", "This bucket is closed for now."}
	errInternal    = &fault{http.StatusInternalServerError, "InternalError", "The storage did not do this, or nobody can tell. Try again."}
	errFull        = &fault{http.StatusForbidden, "QuotaExceeded", "There is no room for more files."}
	errNoKey       = &fault{http.StatusNotFound, "NoSuchKey", "There is no such file."}
	errNoUpload    = &fault{http.StatusNotFound, "NoSuchUpload", "There is no such upload. Begin it anew."}
	errCondition   = &fault{http.StatusPreconditionFailed, "PreconditionFailed", "The condition does not hold."}
)

// passed are words of a storage an app has to hear as they are.
var passed = func() map[string]*fault {
	out := map[string]*fault{errNoUpload.code: errNoUpload, errNoKey.code: errNoKey, errCondition.code: errCondition, errNameLong.code: errNameLong}
	for _, f := range []*fault{
		{http.StatusNotFound, "NoSuchTagSet", "The file has no tags."},
		{http.StatusConflict, "ConditionalRequestConflict", "Somebody else wrote this file at the same time."},
		{http.StatusForbidden, "InvalidObjectState", "The file lies in cold storage."},
		{http.StatusBadRequest, "InvalidPart", "A part is missing or has another fingerprint."},
		{http.StatusBadRequest, "InvalidPartOrder", "The parts are not in order."},
		{http.StatusBadRequest, "InvalidRequest", "The request cannot be used like this."},
		{http.StatusBadRequest, "EntityTooSmall", "A part is too small."},
		{http.StatusBadRequest, "EntityTooLarge", "The file is too large."},
		{http.StatusBadRequest, "InvalidArgument", "A value of the request cannot be used."},
		{http.StatusBadRequest, "InvalidTag", "The tags cannot be used."},
		{http.StatusBadRequest, "MetadataTooLarge", "The headers of the file are too large."},
		{http.StatusRequestedRangeNotSatisfiable, "InvalidRange", "The file has no such part."},
		{http.StatusRequestedRangeNotSatisfiable, "InvalidPartNumber", "The file has no such part."},
	} {
		out[f.code] = f
	}
	return out
}()

func asFault(err error) *fault {
	if f, ok := errors.AsType[*fault](err); ok {
		return f
	}
	if no, ok := errors.AsType[*s3.Refusal](err); ok {
		if f := passed[no.Code]; f != nil {
			return f
		}
		if no.Code == "NoSuchBucket" {
			return errClosed
		}
		if no.Status == http.StatusRequestedRangeNotSatisfiable {
			return passed["InvalidRange"]
		}
	}
	for _, x := range []struct {
		is error
		f  *fault
	}{
		{objects.ErrUnclear, errInternal},
		{objects.ErrNotFound, errNoKey},
		{objects.ErrCondition, errCondition},
		{objects.ErrInvalid, passed["InvalidRequest"]},
		{objects.ErrUnsupported, errUnsupported},
		{objects.ErrFull, errFull},
		{objects.ErrSlow, errBusy},
		{objects.ErrClosed, errClosed},
		{objects.ErrAway, errAway},
		{objects.ErrDenied, errAway},
		{objects.ErrClock, errAway},
	} {
		if errors.Is(err, x.is) {
			return x.f
		}
	}
	return errInternal
}
