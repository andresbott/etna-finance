#!/bin/sh
# Starts the container image given as $1 and checks that it works: `make docker-test` runs it. It uses the restrictions of
# a hardened Kubernetes pod: a read-only root file system, no capabilities and no new privileges.
set -eu

image=${1:?usage: smoke-test.sh <image>}
name="etna-smoke-$$"
volume="$name-data"

cleanup() {
	docker rm -f "$name" >/dev/null 2>&1 || true
	docker volume rm -f "$volume" >/dev/null 2>&1 || true
}
trap cleanup EXIT
trap 'exit 1' INT TERM

fail() {
	echo "❌ $1"
	echo "--- container log"
	docker logs "$name" 2>&1 || true
	exit 1
}

# start: run the image on the test volume and wait until it answers. The test trusts every address, because the address
# that Docker connects from differs between machines. The port is published on the loopback address only.
start() {
	docker run -d --name "$name" --read-only --tmpfs /tmp --cap-drop ALL --security-opt no-new-privileges \
		-e ETNA_AUTH_PROXYHEADER_TRUSTEDPROXIES_0=0.0.0.0/0 \
		-v "$volume:/var/lib/etna-finance" -p 127.0.0.1::8085 "$image" >/dev/null
	url="http://$(docker port "$name" 8085/tcp)"
	tries=0
	until curl -fsS -o /dev/null "$url/" 2>/dev/null; do
		tries=$((tries + 1))
		[ "$tries" -lt 30 ] || fail "the server does not answer after 30 seconds"
		sleep 1
	done
}

# stop: SIGTERM must end the server cleanly, as when Kubernetes stops a pod.
stop() {
	docker stop -t 30 "$name" >/dev/null
	code=$(docker inspect -f '{{.State.ExitCode}}' "$name")
	[ "$code" = 0 ] || fail "the server stopped with exit code $code"
}

# Without the address of a proxy, the image must refuse to start: it would be open to everyone.
docker run -d --name "$name" "$image" >/dev/null
tries=0
while [ "$(docker inspect -f '{{.State.Running}}' "$name")" = true ]; do
	tries=$((tries + 1))
	[ "$tries" -lt 10 ] || fail "the image starts without a trusted proxy"
	sleep 1
done
[ "$(docker inspect -f '{{.State.ExitCode}}' "$name")" != 0 ] || fail "the image exits without an error when no proxy is trusted"
docker logs "$name" 2>&1 | grep -q ETNA_AUTH_PROXYHEADER_TRUSTEDPROXIES_0 ||
	fail "the error does not name the variable of the trusted proxies"
docker rm "$name" >/dev/null

start
curl -fsS "$url/" | grep -q '<div id="app"' || fail "the web UI is not in the image"
code=$(curl -s -o /dev/null -w '%{http_code}' "$url/api/v0/me")
[ "$code" = 401 ] || fail "the API answers $code instead of 401 to a request without a user"
curl -fsS -H 'Remote-User: smoke' "$url/api/v0/me" | grep -q smoke || fail "the API does not return the user of the proxy"
docker exec "$name" test -s /var/lib/etna-finance/carbon.db || fail "the database is not on the volume"
docker exec "$name" test -f /usr/share/zoneinfo/Europe/Zurich || fail "the time zones are not in the image"
stop

# A new container must start with the data of the old one.
docker rm "$name" >/dev/null
start
stop

echo "✅ the image $image works"
