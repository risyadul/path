#!/bin/sh
# Ready when the bucket exists and accepts a signed write: PUT, then DELETE,
# a probe object outside the replay/ prefix with the replay credentials.
set -eu
test -f /tmp/path-seaweedfs-ready
bucket=${PATH_S3_BUCKET:-path-replay}
url="http://127.0.0.1:8333/$bucket/healthcheck/probe"
auth="$PATH_S3_ACCESS_KEY:$PATH_S3_SECRET_KEY"
put=$(printf ok | curl -s -o /dev/null -w '%{http_code}' --max-time 2 -X PUT --data-binary @- \
    --aws-sigv4 "aws:amz:us-east-1:s3" --user "$auth" "$url")
delete=$(curl -s -o /dev/null -w '%{http_code}' --max-time 2 -X DELETE \
    --aws-sigv4 "aws:amz:us-east-1:s3" --user "$auth" "$url")
if [ "$put" != 200 ] || [ "$delete" != 204 ]; then
    echo "S3 probe failed: PUT $put, DELETE $delete" >&2
    exit 1
fi
