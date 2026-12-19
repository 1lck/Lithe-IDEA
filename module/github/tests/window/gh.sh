#!/bin/sh
# Only available to the isolated macOS smoke session, never part of the package.
set -eu
[ "$#" -eq 7 ]
[ "$7" = 'repos/demo/repo/pulls?state=open&per_page=20&page=1' ]
printf 'HTTP/2 200 OK\r\n\r\n%s' '[{"number":7,"title":"Native round trip","state":"open","user":{"login":"fixture"}}]'
