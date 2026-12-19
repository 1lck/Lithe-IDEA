#!/bin/sh
# Only available to the isolated macOS smoke session, never part of the package.
set -eu
[ "$#" -eq 7 ]
[ "$7" = 'search/issues?q=involves%3A%40me+is%3Aopen+archived%3Afalse&sort=updated&order=desc&per_page=20&page=1' ]
printf 'HTTP/2 200 OK\r\n\r\n%s' '{"items":[{"number":7,"title":"Native round trip","state":"open","user":{"login":"fixture"},"repository_url":"https://api.github.com/repos/demo/repo"}]}'
