#!/bin/sh
# Runs PK95 Core 1.43 and 2.0 for the upgrade test the way they run in the LXC: docker compose in /opt/pk95.
# Called by internal/web/upgrade_test.go, prepared by tools/upgrade/ci.sh.
set -eu
DIR=/opt/pk95
HERE=$(cd "$(dirname "$0")" && pwd)
REPO=localhost:5000/pk95core

php() {
    docker cp -q "$HERE/old.php" pk95core:/tmp/old.php >&2
    docker exec -u www-data pk95core php /tmp/old.php "$@"
}
image() { docker image inspect -f '{{.Id}}' "$1"; }
running() { docker inspect -f '{{.Image}}' pk95core 2>/dev/null || true; }
up() { # what a person does by hand: change the tag, docker compose up -d
    sed -i "s#image: $REPO:.*#image: $REPO:$1#" "$DIR/docker-compose.yml"
    docker compose --project-directory "$DIR" up -d >&2
}

case $1 in
old) up "$([ -f $DIR/.later ] && echo 1.43.1 || echo latest)" ;;
new)
    if [ -f $DIR/.later ]; then
        up latest
    else # the first time with the button of 1.43
        touch $DIR/.later
        # a folder of backups that is root's, as Docker or an older Core left it on a live LXC
        sudo install -d -o 0 -g 0 -m 750 "$DIR/backups/file"
        docker tag pk95core:new $REPO:latest
        docker push -q $REPO:latest >&2
        php update >&2
        i=0
        while [ "$(running)" != "$(image pk95core:new)" ]; do
            i=$((i + 1))
            if [ $i -gt 90 ]; then docker logs pk95core-updater >&2 || true; docker ps -a >&2; exit 1; fi
            sleep 1
        done
    fi ;;
php) shift; php "$@" ;;
file) docker exec pk95core stat -c '%a %u' "/app/storage/$2" ;;
backups) sudo stat -c '%a %u' "$DIR/backups/$2" ;;
esac
