# API of PK95 ProxApps 2.0

Contract between PK95 ProxApps 2.0 (Go) and the pages of PK95 Core 2.0. It replaces `/api/bridge`, which ran
the PHP components of ProxApps 1.x for Core. The general part (`/core/*`, events, backup) is in
[app-protocol.md](app-protocol.md) and stays as it is; so does `GET {core}/api/v1/context`.

ProxApps 2.0 needs Core 2.0 and the other way round. Core 1.x never installs 2.0 (its limit for ProxApps is
"below 2.0.0"); Core 2.0 asks for an update of an older ProxApps.

## Rules

- Under Core every call has the bearer token, without a valid one: 401. Alone, the session of the app's own
  interface counts as well.
- JSON in `snake_case`. Times are milliseconds since 1970 or `null`. Lists are never `null`. Ids are numbers.
- Refused input is `422 {"error": "…", "fields": {"name": "…"}}`. `error` is a sentence for a message, `fields`
  has the text for each field. Texts are German and word by word those of 1.x.
- `404` unknown, `409` not possible right now (something runs, nothing to cancel), `502` Proxmox or the
  container gave an error or no answer, `400` for unreadable JSON or more than 1 MB. All with `error`.
- Empty texts are `""`, not `null`.
- `PUT` of settings and connections changes only the fields that are sent.
- **Secrets only go in.** Token secrets are never in an answer, only `has_secret`. Typed passwords of the deploy
  form go to `POST /api/deployments` only. The one exception is `GET /api/deployments/{id}/secrets`, which the
  user asks for with a click (`Cache-Control: no-store`). No secret is ever logged.
- Reading never changes anything. Slow calls (Proxmox) answer within 25 seconds, `status` within 10.

## Overview

`GET /api/summary`

```json
{"deployments": {"queued": 0, "running": 1, "removing": 0, "success": 9, "failed": 1, "cancelled": 0, "removed": 3},
 "connections": 1, "profiles": 2, "apps": 11, "updates": 2}
```

`updates`: managed containers with pending updates. All states are always there.

`GET /api/steps`: the steps in their order, they only change with the version.

```json
{"deploy": [{"key": "validate", "label": "Prüfungen"}], "remove": [{"key": "r_check", "label": "Prüfungen"}],
 "update": [{"key": "u_check", "label": "Prüfen"}]}
```

## Catalog

`GET /api/apps` → `{"apps": [App], "errors": [{"file": "<folder>/app.yaml", "error": "…"}]}`

App: `id, name, summary, category, version, website, tags[], has_icon, resources {cores, memory, swap, disk},
deployed` (number of deployments with state `success`), `template` (package of the container template). Searching is up to the page.

`GET /api/apps/{id}` → App and `description, source, hostname, has_app_update, proxy` (bool: the app has
a target for a reverse proxy), `parameters[]`:
`key, label, type (text|password|number|boolean|select|…), required, help, generate, min_length, pattern, min, max,
options [{value, label}]`.

`GET /api/apps/{id}/icon` → the SVG. As today.

## Deploy form

The rules of the form (what follows from a connection, a profile or an address) live in ProxApps, so both
interfaces behave the same. The call keeps nothing and changes nothing.

`POST /api/apps/{id}/form`

```json
{"from": 12, "values": {"…": "…"}, "changed": "node"}
```

- Without `values`: a new form, with `from` the copy of a deployment of the same app (an unknown one is ignored).
- With `values` and `changed`: the user changed this field. Only these need a call:
  `connection_id`, `node`, `profile_id`, `net_mode`, `ip`, `vmid`.
- With `values` and `action`: `reload` (read nodes and storages again, keep what is chosen), `suggest_ip`,
  `suggest_vmid`.

`values`: `connection_id` (number or null), `node, hostname, vmid, cores, memory, swap, disk, rootfs_storage,
template_storage, template, profile_id` (number or null), `net_mode (static|dhcp), ip, prefix, gateway, bridge, vlan,
dns, searchdomain, firewall, unprivileged, nesting, onboot, tags, ssh_keys, apt_upgrade, destroy_on_failure,
subdomain, proxy, params {KEY: value}`. Numbers in fields may come as text, just as typed, also invalid; ProxApps
gives them back as text. Never in it: `root_password` and parameters of type `password`.

Answer:

```json
{"values": {"…": "…"},
 "cloned_from": 12,
 "nodes": [{"node": "pve1", "status": "online", "maxcpu": 8, "cpu": 0.1, "maxmem": 1, "mem": 1}],
 "options": {"rootdir": [{"storage": "local-zfs", "type": "zfspool", "avail": 1, "total": 1}], "vztmpl": [],
             "bridges": [{"iface": "vmbr0", "comments": "", "cidr": null, "vlan_aware": true}],
             "templates": {"local": {"local": [{"volid": "…", "name": "…", "size": 1}],
                                     "downloadable": [{"name": "…", "version": "…"}]}}},
 "checks": {"vmid": {"ok": true, "msg": "frei"}, "ip": null},
 "fields": {"ip": "Im Pool des Profils ist keine Adresse mehr frei."},
 "problem": "",
 "vmid_pattern": "{o3}{o4:03}"}
```

- `nodes` and `options` are only there when they were read again (new form, `connection_id`, `node`, `reload`).
  Missing means: keep what you have.
- `problem`: why Proxmox gave nothing. The answer is still `200` and the form stays usable.
- `checks`: the badges next to VMID and IP, `null` = none. `vmid_pattern`: the pattern that holds now, or `null`.
- The page does itself, without a call: clear a template its new storage does not have, recommended
  resources, names of ports (`ports` below), errors of a field that was changed.

`GET /api/apps/{id}/form/lists` → what the form needs once:
`{"connections": [{id, name, url}], "profiles": [Profile], "public_key": "ssh-ed25519 …",
"ports": [{"port": "8080", "proto": "tcp", "label": "…"}]}`. In `ports` the placeholders (`{KEY}`, as in the
catalog) are left as they are: the page fills in the parameters, `ip`, `hostname` and `vmid`.

`POST /api/deployments` `{"app_id": "…", "values": {… , "root_password": "…", "params": {…, "SECRET": "…"}}}`
→ `201 {"id": 13}`. Errors of parameters have the field `param_<KEY>`. When Proxmox does not answer while checking:
`502`, with the `fields` found so far.

## Deployments

Deployment: `id, app_id, app_name, has_icon, connection {id, name} | null, node, vmid, hostname, net_mode
(static|dhcp), ip, status (queued|running|removing|success|failed|cancelled|removed), step, error, cancel_requested, active, managed,
app_version, latest_version, app_update` (a newer version of the app), `os_updates` (number or null), `has_updates,
updates_checked_at, update_check_error, created_at, finished_at`.

- `GET /api/deployments?page=` → `{"running": [], "live": [], "history": Page}`: the three parts of the page without
  a filter (active, `success`, the rest), newest first.
- `GET /api/deployments?status=active|success|failed|cancelled|removed|…&page=` → `{"list": Page, "active": true}`.
  `active`: something runs, the page asks again soon.
- `GET /api/deployments?limit=8` → `{"list": Page, …}`: the newest ones, for the start page.
- Page: `{"items": [Deployment], "page": 1, "pages": 1, "total": 1}`, 50 per page. A page after the end is the last
  one, `limit` is at most 500, an unknown status gives an empty list.

`GET /api/deployments/{id}` → Deployment and

- `spec`: as stored, without secrets (parameters of type `password` are missing)
- `result`: `{url, user, notes, container_created, container_removed, removal_error, removal_step}`, empty values
  missing
- `secrets`: `{"root_password": true, "password": false}`: which ones there are to show
- `can_manage`: start, stop and remove are possible
- `steps`, `remove_steps`: `[{"key", "label", "state": "done|active|error|pending"}]`
- `update_runs`: the last 10, newest first; `update_active`: an update or a rollback waits or runs
- `rollback_active`: a rollback waits or runs. The run keeps its status until it is done (`rolled_back`)
- `action_running`: `start|shutdown|stop|reboot` while Proxmox still works on it, else `""`
- `last_log_id`

UpdateRun: `id, deployment_id, status, status_label, trigger (manual|schedule), step, step_label, snapshot,
snapshot_exists, from_version, to_version, os_packages, error, active, created_at, started_at, finished_at`.

| Call | |
|---|---|
| `GET /api/deployments/{id}/logs?after=&limit=` | `{"lines": [{id, level, step, message, at, update_run_id}], "last_id": 9}`, oldest first. Without `after` the last 5000, with it at most 2000 |
| `GET /api/deployments/{id}/status` | live: `{"status": "running", uptime, mem, maxmem, cpu, cpus}`; `{"status": null}` while there is no container to ask, also when none was ever created or it has been taken away again; on an error `{"status": "unbekannt", "error": "…"}` with 200 |
| `GET /api/deployments/{id}/secrets` | `{"root_password": "…", "password": "…"}` |
| `POST /api/deployments/{id}/cancel` | `{"cancelled": true}` = it had not started yet, `false` = asked to stop. 409 with the text of 1.x |
| `POST /api/deployments/{id}/action` | `{"action": "start\|shutdown\|stop\|reboot"}` → 204 when it is done within 20 s, else 202 `{"running": true}`: the app goes on waiting (`action_running`) and writes the end into the log. 502 with the text of 1.x when it fails within that time; 409 while another action, an update or a rollback runs |
| `POST /api/deployments/{id}/remove` | removes the container → 202 |
| `DELETE /api/deployments/{id}` | only the entry → 204 |
| `POST /api/deployments/{id}/check` | looks for updates → 202; 409 for a container that is not managed |
| `POST /api/deployments/{id}/update` | → 202 `{"run_id": 5}` |
| `POST /api/deployments/{id}/rollback` | `{"run_id": 5}` → 202 `{"run_id": 5}`, the same run: a rollback has none of its own, its lines in the log belong to this one. A run of another deployment is 404 |

## Updates

- `GET /api/updates` → `{"deployments": [Deployment + "last_run": UpdateRun | null], "active": false, "pending": 2,
  "timezone": "Europe/Berlin"}`: the managed containers. `active`: an update, a search or a rollback waits or runs.
- `POST /api/updates/check` → 202. `POST /api/updates` updates all that have pending ones → 202 `{"queued": 2}`
  (0 is no error).

## Connections

Connection: `id, name, url, token_id, has_secret, tls_mode (pin|verify), fingerprint, pool, deployments,
active_deployments`.

- `GET /api/connections` → `{"connections": [Connection]}`, `GET /api/connections/{id}`
- `POST /api/connections`, `PUT /api/connections/{id}`: `name, url, token_id, token_secret, tls_mode, fingerprint,
  pool` → `{"id": 1, "version": "9.1", "nodes": ["pve1"]}`. It tests before it saves. An empty or missing
  `token_secret` keeps the old one, but never for another address (422). If the certificate is no longer the
  accepted one: `409` with `fields.fingerprint` and `fetched` (the new fingerprint).
- `DELETE /api/connections/{id}` → 204, 409 while a deployment uses it
- `POST /api/connections/fingerprint` `{"url"}` → `{"url": "https://…:8006", "fingerprint": "AA:BB:…"}`, else 502
- `GET /api/connections/{id}/status` → `{"ok": true, "error": null, "version": "9.1", "nodes": [Node], "guests": 12}`,
  an unreachable server is `ok: false` with 200

## Network profiles and settings

Profile: `id, name, bridge, vlan` (number or null)`, cidr, prefix, gateway, dns, searchdomain, pool_start, pool_end,
vmid_pattern, firewall, is_default`.

- `GET /api/profiles` → `{"profiles": [Profile]}` (default first, as in 1.x), `GET /api/profiles/{id}`,
  `POST /api/profiles`, `PUT /api/profiles/{id}` (whole profile) → `{"id": 1}`, `DELETE /api/profiles/{id}` → 204
- `POST /api/profiles/preview` `{vmid_pattern, cidr, pool_start, vlan}` → `{"text": "192.0.2.10 → VMID 2010"}`, `""` without
  a pattern
- `GET /api/settings`, `PUT /api/settings`: `vmid_min, vmid_max, vmid_pattern, timezone, default_tags, apt_upgrade,
  destroy_on_failure, authorized_keys, auto_update_enabled, auto_update_time, snapshot_before_update, auto_rollback,
  keep_snapshots`. `PUT` answers with all of them as stored.
- `GET /api/deployer-key` → `{"public_key": "ssh-ed25519 …"}` (`""` when it cannot be read),
  `POST /api/deployer-key` makes a new pair → the same answer
