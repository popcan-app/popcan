package gate

import (
	"net/http"
	"slices"
	"strings"
)

// operation is one thing the gate does. need are the words of the query that name it, may those that belong to it and takes
// the headers that change what it does. A request with anything else is refused, never done without it.
type operation struct {
	method string
	of     int
	need   []string
	may    []string
	takes  []string
	do     func(v *visit) error
}

const (
	ofAll = iota
	ofBucket
	ofFile
)

var (
	fileHeaders = []string{"x-amz-meta-", "x-amz-tagging"}
	copyHeaders = append([]string{
		"x-amz-copy-source", "x-amz-copy-source-if-match", "x-amz-copy-source-if-none-match", "x-amz-copy-source-if-modified-since",
		"x-amz-copy-source-if-unmodified-since", "x-amz-metadata-directive", "x-amz-tagging-directive",
	}, fileHeaders...)
	partHeaders = []string{
		"x-amz-copy-source", "x-amz-copy-source-if-match", "x-amz-copy-source-if-none-match", "x-amz-copy-source-if-modified-since",
		"x-amz-copy-source-if-unmodified-since", "x-amz-copy-source-range",
	}
	pages = []string{"prefix", "delimiter", "max-keys", "encoding-type"}
)

var operations = []operation{
	{http.MethodGet, ofAll, nil, []string{"prefix", "max-buckets", "continuation-token", "bucket-region"}, nil, (*visit).buckets},

	{http.MethodHead, ofBucket, nil, nil, nil, (*visit).headBucket},
	{http.MethodGet, ofBucket, []string{"location"}, nil, nil, (*visit).location},
	{http.MethodGet, ofBucket, []string{"versioning"}, nil, nil, (*visit).versioning},
	{http.MethodGet, ofBucket, []string{"uploads"}, []string{"prefix", "delimiter", "key-marker", "upload-id-marker", "max-uploads", "encoding-type"}, nil, (*visit).uploads},
	{http.MethodGet, ofBucket, []string{"list-type"}, append([]string{"continuation-token", "start-after", "fetch-owner"}, pages...), nil, (*visit).listTwo},
	{http.MethodGet, ofBucket, nil, append([]string{"marker"}, pages...), nil, (*visit).listOne},
	{http.MethodPut, ofBucket, nil, nil, nil, (*visit).makeBucket},
	{http.MethodDelete, ofBucket, nil, nil, nil, (*visit).refuse},
	{http.MethodPost, ofBucket, []string{"delete"}, nil, nil, (*visit).deleteMany},

	{http.MethodGet, ofFile, nil, []string{"partNumber"}, nil, (*visit).get},
	{http.MethodHead, ofFile, nil, []string{"partNumber"}, nil, (*visit).get},
	{http.MethodGet, ofFile, []string{"tagging"}, nil, nil, (*visit).tags},
	{http.MethodPut, ofFile, []string{"tagging"}, nil, nil, (*visit).setTags},
	{http.MethodDelete, ofFile, []string{"tagging"}, nil, nil, (*visit).setTags},
	{http.MethodGet, ofFile, []string{"uploadId"}, []string{"max-parts", "part-number-marker", "encoding-type"}, nil, (*visit).parts},
	{http.MethodPut, ofFile, nil, nil, copyHeaders, (*visit).put},
	{http.MethodPut, ofFile, []string{"partNumber", "uploadId"}, nil, partHeaders, (*visit).putPart},
	{http.MethodDelete, ofFile, nil, nil, nil, (*visit).delete},
	{http.MethodDelete, ofFile, []string{"uploadId"}, nil, nil, (*visit).abort},
	{http.MethodPost, ofFile, []string{"uploads"}, nil, fileHeaders, (*visit).begin},
	{http.MethodPost, ofFile, []string{"uploadId"}, nil, []string{"x-amz-mp-object-size"}, (*visit).complete},
}

// harmless headers change nothing here: they were read with the signature, or ask for what everybody gets.
var harmless = []string{
	"x-amz-date", "x-amz-content-sha256", "x-amz-decoded-content-length", "x-amz-trailer", "x-amz-user-agent", "x-amz-request-payer",
	"x-amz-acl", "x-amz-storage-class", "x-amz-sdk-checksum-algorithm", "x-amz-optional-object-attributes", "x-amz-object-ownership",
}

func ignored(low string) bool {
	return slices.Contains(harmless, low) || strings.HasPrefix(low, "x-amz-grant-") || strings.HasPrefix(low, checksum)
}

func takes(list []string, low string) bool {
	return slices.ContainsFunc(list, func(x string) bool { return x == low || strings.HasSuffix(x, "-") && strings.HasPrefix(low, x) })
}

func (v *visit) route() (func(*visit) error, error) {
	of := ofFile
	switch {
	case v.bucket == "":
		of = ofAll
	case v.name == "":
		of = ofBucket
	}
	words := []string{}
	for name, values := range v.q {
		low := strings.ToLower(name)
		switch {
		case strings.HasPrefix(low, "x-"):
		case strings.HasPrefix(name, "response-") && v.r.Method != http.MethodPut && v.r.Method != http.MethodPost && v.r.Method != http.MethodDelete:
		case len(values) != 1:
			return nil, errArgument
		default:
			words = append(words, name)
		}
	}
	for _, op := range operations {
		if op.method != v.r.Method || op.of != of || !within(op.need, words) || !within(words, append(slices.Clone(op.need), op.may...)) {
			continue
		}
		for name := range v.r.Header {
			low := strings.ToLower(name)
			if x := v.r.Header.Get(name); low == "x-amz-server-side-encryption" && x == "AES256" || low == "x-amz-bucket-object-lock-enabled" && x == "false" {
				continue
			}
			if strings.HasPrefix(low, "x-amz-") && !ignored(low) && !takes(op.takes, low) {
				return nil, errUnsupported
			}
		}
		return op.do, nil
	}
	return nil, errUnsupported
}

func within(some, all []string) bool {
	return !slices.ContainsFunc(some, func(x string) bool { return !slices.Contains(all, x) })
}
