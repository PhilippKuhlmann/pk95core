#!/bin/sh
# From PK95 Core 1.43 to 2.0 and back with real containers. Only for a machine of its own: it uses /opt/pk95,
# port 8080 and the container names of a real installation.
#   sh tools/upgrade/ci.sh <image of 1.43> <image of 2.0>
set -eu
cd "$(dirname "$0")/../.."
if [ -z "${CI:-}" ] || [ -e /opt/pk95 ]; then echo "Nur auf einem leeren Testrechner (CI=1, ohne /opt/pk95)" >&2; exit 1; fi

docker pull -q "$1"
docker tag "$1" localhost:5000/pk95core:latest
docker tag "$1" localhost:5000/pk95core:1.43.1
docker tag "$2" pk95core:new
docker run -d --name registry -p 127.0.0.1:5000:5000 registry:2
i=0; until curl -fs http://localhost:5000/v2/ >/dev/null; do i=$((i + 1)); [ $i -lt 30 ]; sleep 1; done
docker push -q localhost:5000/pk95core:latest
docker push -q localhost:5000/pk95core:1.43.1

sudo mkdir -p /opt/pk95
sudo chown "$(id -u):$(id -g)" /opt/pk95
sed 's#image: ghcr.io/.*#image: localhost:5000/pk95core:latest#' docker-compose.yml > /opt/pk95/docker-compose.yml
echo 'APP_URL=https://core.example.com' > /opt/pk95/.env

PK95_UPGRADE="$PWD/tools/upgrade/docker.sh" PK95_UPGRADE_URL=http://127.0.0.1:8080 PK95_UPGRADE_DOCKER=1 \
    go test ./internal/web -run TestUpgradeAndBack -v -count=1 -timeout 15m || {
    docker ps -a
    docker logs --tail 60 pk95core
    exit 1
}
