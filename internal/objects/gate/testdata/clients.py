import hashlib, io, os, sys, threading, urllib.request, urllib.error
import boto3
from boto3.s3.transfer import TransferConfig
from botocore.client import Config
from botocore.exceptions import ClientError

endpoint = os.environ["S3_ENDPOINT"]


def client(key=None, secret=None, **more):
    return boto3.client(
        "s3", endpoint_url=endpoint, region_name="us-east-1", aws_access_key_id=key, aws_secret_access_key=secret,
        config=Config(signature_version="s3v4", s3={"addressing_style": "path"}, retries={"max_attempts": 1}, **more))


s3 = client()
bad = 0


def step(name):
    def run(f):
        global bad
        try:
            f()
            print("ok   boto3", name)
        except Exception as e:
            bad += 1
            print("FAIL boto3", name, type(e).__name__, e)
    return run


def refused(code, f):
    try:
        f()
    except ClientError as e:
        assert e.response["Error"]["Code"] == code, e
        return
    raise AssertionError("was not refused")


BIG = os.urandom(21 * 1024 * 1024 + 7)


@step("put, get, head with every checksum")
def _():
    for sum in ["CRC32", "SHA1", "SHA256", "CRC32C", "CRC64NVME"]:
        try:
            out = s3.put_object(Bucket="files", Key="sum/" + sum, Body=b"hello", ChecksumAlgorithm=sum)
        except Exception as e:
            if "CRT" in str(e):
                continue
            raise
        assert out["Checksum" + sum]
        assert s3.get_object(Bucket="files", Key="sum/" + sum, ChecksumMode="ENABLED")["Body"].read() == b"hello"


@step("a stream of unknown kind, chunked with a trailer")
def _():
    class Stream(io.RawIOBase):
        def __init__(self): self.b = io.BytesIO(BIG)
        def readable(self): return True
        def read(self, n=-1): return self.b.read(n)
    s3.put_object(Bucket="files", Key="stream", Body=Stream(), ContentLength=len(BIG))
    assert hashlib.md5(s3.get_object(Bucket="files", Key="stream")["Body"].read()).digest() == hashlib.md5(BIG).digest()


@step("names")
def _():
    for key in ["a b/c+d", "ü/日本 語.txt", "q?x=1&y#z", "100%/%2e%2e/x", "~t'(*)!@$,;:=", "back\\slash", "dir/", "x" * 200 + "/" + "y" * 200]:
        s3.put_object(Bucket="files", Key=key, Body=b"" if key.endswith("/") else key.encode())
        got = s3.get_object(Bucket="files", Key=key)["Body"].read()
        assert got == (b"" if key.endswith("/") else key.encode()), key
        assert key in [o["Key"] for p in s3.get_paginator("list_objects_v2").paginate(Bucket="files", Prefix=key[:3]) for o in p.get("Contents", [])], key
        url = s3.generate_presigned_url("get_object", Params={"Bucket": "files", "Key": key})
        assert urllib.request.urlopen(url).read() == got, key


@step("upload in parts and back")
def _():
    t = TransferConfig(multipart_threshold=6 << 20, multipart_chunksize=5 << 20, max_concurrency=8)
    s3.upload_fileobj(io.BytesIO(BIG), "files", "big", Config=t, ExtraArgs={"ContentType": "x/y", "Metadata": {"Who": "me"}, "Tagging": "a=1&b=2"})
    h = s3.head_object(Bucket="files", Key="big")
    assert h["ContentType"] == "x/y" and h["Metadata"] == {"who": "me"} and h["ContentLength"] == len(BIG), h
    out = io.BytesIO()
    s3.download_fileobj("files", "big", out, Config=t)
    assert out.getvalue() == BIG
    assert {t["Key"]: t["Value"] for t in s3.get_object_tagging(Bucket="files", Key="big")["TagSet"]} == {"a": "1", "b": "2"}


@step("copy, also in parts and with new headers")
def _():
    t = TransferConfig(multipart_threshold=6 << 20, multipart_chunksize=5 << 20)
    s3.copy({"Bucket": "files", "Key": "big"}, "other", "big copy/ü", Config=t)
    assert s3.get_object(Bucket="other", Key="big copy/ü")["Body"].read() == BIG
    s3.copy_object(Bucket="other", Key="big copy/ü", CopySource="other/big%20copy/%C3%BC", MetadataDirective="REPLACE", ContentType="t/u", Metadata={"n": "1"})
    h = s3.head_object(Bucket="other", Key="big copy/ü")
    assert h["ContentType"] == "t/u" and h["Metadata"] == {"n": "1"}, h


@step("ranges and conditions")
def _():
    tag = s3.put_object(Bucket="files", Key="cond", Body=b"0123456789")["ETag"]
    get = lambda **k: s3.get_object(Bucket="files", Key="cond", **k)
    assert get(Range="bytes=2-4")["Body"].read() == b"234"
    assert get(Range="bytes=-3")["Body"].read() == b"789"
    assert get(Range="bytes=7-")["ContentRange"] == "bytes 7-9/10"
    refused("InvalidRange", lambda: get(Range="bytes=50-60"))
    refused("304", lambda: get(IfNoneMatch=tag))
    refused("PreconditionFailed", lambda: get(IfMatch='"no"'))
    refused("PreconditionFailed", lambda: s3.put_object(Bucket="files", Key="cond", Body=b"x", IfNoneMatch="*"))
    refused("PreconditionFailed", lambda: s3.put_object(Bucket="files", Key="cond", Body=b"x", IfMatch='"no"'))
    s3.put_object(Bucket="files", Key="cond", Body=b"y", IfMatch=tag)
    s3.put_object(Bucket="files", Key="cond new", Body=b"y", IfNoneMatch="*")


@step("lists in pages, both forms, folders")
def _():
    for i in range(25):
        s3.put_object(Bucket="files", Key="l/%02d/x" % i, Body=b"")
        s3.put_object(Bucket="files", Key="l/%02d" % i + ".t", Body=b"")
    for op in ["list_objects", "list_objects_v2"]:
        for size in [1, 2, 7, 1000]:
            keys, folders = [], []
            for p in s3.get_paginator(op).paginate(Bucket="files", Prefix="l/", Delimiter="/", PaginationConfig={"PageSize": size}):
                keys += [o["Key"] for o in p.get("Contents", [])]
                folders += [o["Prefix"] for o in p.get("CommonPrefixes", [])]
            assert keys == ["l/%02d.t" % i for i in range(25)] and folders == ["l/%02d/" % i for i in range(25)], (op, size, keys, folders)


@step("delete, one and many")
def _():
    out = s3.delete_objects(Bucket="files", Delete={"Objects": [{"Key": "l/%02d.t" % i} for i in range(25)] + [{"Key": "never there"}]})
    assert len(out["Deleted"]) == 26 and not out.get("Errors"), out
    s3.delete_object(Bucket="files", Key="l/00/x")
    s3.delete_object(Bucket="files", Key="l/00/x")
    refused("NoSuchKey", lambda: s3.get_object(Bucket="files", Key="l/00/x"))
    refused("404", lambda: s3.head_object(Bucket="files", Key="l/00/x"))


@step("uploads: list, parts, abort")
def _():
    id = s3.create_multipart_upload(Bucket="files", Key="open ü")["UploadId"]
    s3.upload_part(Bucket="files", Key="open ü", UploadId=id, PartNumber=3, Body=b"abc")
    assert [u["UploadId"] for u in s3.list_multipart_uploads(Bucket="files")["Uploads"]] == [id]
    assert [(p["PartNumber"], p["Size"]) for p in s3.list_parts(Bucket="files", Key="open ü", UploadId=id)["Parts"]] == [(3, 3)]
    s3.abort_multipart_upload(Bucket="files", Key="open ü", UploadId=id)
    refused("NoSuchUpload", lambda: s3.upload_part(Bucket="files", Key="open ü", UploadId=id, PartNumber=1, Body=b"abc"))


@step("presigned put, with headers and wrong ones")
def _():
    url = s3.generate_presigned_url("put_object", Params={"Bucket": "files", "Key": "pre", "ContentType": "a/b"})
    def put(kind):
        return urllib.request.urlopen(urllib.request.Request(url, data=b"pre", method="PUT", headers={"Content-Type": kind}))
    put("a/b")
    assert s3.get_object(Bucket="files", Key="pre")["ContentType"] == "a/b"
    try:
        put("c/d")
    except urllib.error.HTTPError as e:
        assert e.code == 403
    else:
        raise AssertionError("another type was taken")


@step("wrong and foreign keys")
def _():
    refused("SignatureDoesNotMatch", lambda: client(os.environ["AWS_ACCESS_KEY_ID"], "wrong").list_objects_v2(Bucket="files"))
    refused("InvalidAccessKeyId", lambda: client("PCnobody", "wrong").list_objects_v2(Bucket="files"))
    refused("InvalidAccessKeyId", lambda: client(os.environ["FOREIGN_KEY"], os.environ["FOREIGN_SECRET"]).list_objects_v2(Bucket="foreign"))
    refused("AccessDenied", lambda: s3.list_objects_v2(Bucket="foreign"))
    refused("AccessDenied", lambda: s3.copy_object(Bucket="files", Key="x", CopySource="foreign/x"))


@step("buckets")
def _():
    names = [b["Name"] for b in s3.list_buckets()["Buckets"]]
    assert "files" in names and "foreign" not in names
    s3.head_bucket(Bucket="files")
    s3.create_bucket(Bucket="files")
    refused("AccessDenied", lambda: s3.create_bucket(Bucket="fresh-one"))
    assert s3.get_bucket_versioning(Bucket="files").get("Status") is None
    refused("NotImplemented", lambda: s3.get_bucket_acl(Bucket="files"))


@step("many at once")
def _():
    errors = []
    def work(n):
        try:
            c = client()
            for i in range(10):
                c.put_object(Bucket="files", Key=f"many/{n}/{i}", Body=b"%d %d" % (n, i))
                assert c.get_object(Bucket="files", Key=f"many/{n}/{i}")["Body"].read() == b"%d %d" % (n, i)
        except Exception as e:
            errors.append(e)
    all = [threading.Thread(target=work, args=(n,)) for n in range(32)]
    [t.start() for t in all]
    [t.join() for t in all]
    assert not errors, errors[:3]


sys.exit(bad)
