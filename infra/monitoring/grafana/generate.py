"""Generate the Kintsugi Grafana dashboards (classic JSON model).

Edit this file, then run:  python3 grafana/generate.py grafana/dashboards
(from infra/monitoring). Grafana picks up the JSON within a minute.
"""
import json
import sys

DS = {"type": "prometheus", "uid": "prometheus"}
OUT = sys.argv[1]


class Layout:
    def __init__(self):
        self.y = 0
        self.x = 0
        self.row_h = 0
        self.next_id = 1

    def place(self, w, h):
        if self.x + w > 24:
            self.y += self.row_h
            self.x, self.row_h = 0, 0
        pos = {"x": self.x, "y": self.y, "w": w, "h": h}
        self.x += w
        self.row_h = max(self.row_h, h)
        return pos

    def newline(self):
        self.y += self.row_h
        self.x, self.row_h = 0, 0


def target(expr, legend="", ref="A", instant=False, fmt=None):
    t = {"datasource": DS, "expr": expr, "legendFormat": legend, "refId": ref, "range": not instant, "instant": instant}
    if fmt:
        t["format"] = fmt
    return t


def thresholds(steps):
    return {"mode": "absolute", "steps": [{"color": c, "value": v} for v, c in steps]}


def panel(L, kind, title, targets, w, h, unit=None, desc="", steps=None, **extra):
    p = {
        "id": L.next_id,
        "type": kind,
        "title": title,
        "description": desc,
        "datasource": DS,
        "gridPos": L.place(w, h),
        "targets": targets,
        "fieldConfig": {"defaults": {}, "overrides": []},
        "options": {},
    }
    L.next_id += 1
    d = p["fieldConfig"]["defaults"]
    if unit:
        d["unit"] = unit
    d["thresholds"] = thresholds(steps or [(None, "green")])
    if kind == "timeseries":
        d["custom"] = {"fillOpacity": 10, "lineWidth": 1, "showPoints": "never", "spanNulls": False}
        p["options"] = {
            "legend": {"displayMode": "table", "placement": "right", "calcs": ["mean", "max", "lastNotNull"], "sortBy": "Max", "sortDesc": True},
            "tooltip": {"mode": "multi", "sort": "desc"},
        }
    elif kind == "stat":
        d["color"] = {"mode": "thresholds"}
        p["options"] = {"reduceOptions": {"calcs": ["lastNotNull"]}, "colorMode": "background", "graphMode": "area", "textMode": "value"}
    elif kind == "gauge":
        d["color"] = {"mode": "thresholds"}
        d["min"], d["max"] = 0, 100
        p["options"] = {"reduceOptions": {"calcs": ["lastNotNull"]}, "showThresholdMarkers": True}
    elif kind == "bargauge":
        d["color"] = {"mode": "thresholds"}
        d["min"], d["max"] = 0, 100
        p["options"] = {"reduceOptions": {"calcs": ["lastNotNull"]}, "orientation": "horizontal", "displayMode": "lcd", "showUnfilled": True}
    for k, v in extra.items():
        if k == "overrides":
            p["fieldConfig"]["overrides"] = v
        elif k == "defaults":
            d.update(v)
        else:
            p[k] = v
    return p


def row(L, title):
    L.newline()
    p = {"id": L.next_id, "type": "row", "title": title, "collapsed": False, "gridPos": {"x": 0, "y": L.y, "w": 24, "h": 1}, "panels": []}
    L.next_id += 1
    L.y += 1
    return p


def negative_y(regex):
    return [{"matcher": {"id": "byRegexp", "options": regex}, "properties": [{"id": "custom.transform", "value": "negative-Y"}]}]


def dashboard(uid, title, desc, panels, variables, tags):
    return {
        "uid": uid,
        "title": title,
        "description": desc,
        "tags": tags,
        "timezone": "browser",
        "editable": False,
        "graphTooltip": 1,
        "refresh": "30s",
        "time": {"from": "now-6h", "to": "now"},
        "schemaVersion": 41,
        "version": 1,
        "links": [],
        "templating": {"list": variables},
        "annotations": {"list": []},
        "panels": panels,
    }


def query_var(name, label, query, multi=True):
    return {
        "name": name,
        "label": label,
        "type": "query",
        "datasource": DS,
        "query": {"query": query, "refId": name},
        "definition": query,
        "refresh": 2,  # on time range change
        "sort": 1,
        "multi": multi,
        "includeAll": True,
        "allValue": ".*",
        "current": {"selected": True, "text": ["All"], "value": ["$__all"]},
    }


# ---------------------------------------------------------------- containers
L = Layout()
SEL = 'name=~"$container", container_label_com_docker_compose_project=~"$project"'
cpu = f"sum by (name) (rate(container_cpu_usage_seconds_total{{{SEL}}}[$__rate_interval])) * 100"
mem = f"sum by (name) (container_memory_working_set_bytes{{{SEL}}})"
panels = [
    panel(L, "stat", "Running containers", [target(f"count(count by (name) (container_last_seen{{{SEL}}}))", instant=True)], 4, 4,
          desc="Containers cAdvisor currently sees running (in the selected projects)."),
    panel(L, "stat", "CPU (all selected)", [target(f"sum({cpu})", instant=True)], 5, 4, unit="percent",
          desc="100% = one full CPU core, like docker stats."),
    panel(L, "stat", "Memory (all selected)", [target(f"sum({mem})", instant=True)], 5, 4, unit="bytes",
          desc="Working set: usage minus reclaimable page cache, like docker stats."),
    panel(L, "stat", "Unhealthy", [target(f"count(max by (name) (container_health_state{{{SEL}}}) == 0) or vector(0)", instant=True)], 5, 4,
          steps=[(None, "green"), (1, "red")], desc="Containers whose Docker health check is failing."),
    panel(L, "stat", "OOM kills (range)", [target(f"sum(increase(container_oom_events_total{{{SEL}}}[$__range])) or vector(0)", instant=True)], 5, 4,
          steps=[(None, "green"), (1, "red")], defaults={"decimals": 0}, desc="Out-of-memory kills in the selected time range."),
    panel(L, "timeseries", "CPU by container", [target(cpu, "{{name}}")], 24, 9, unit="percent",
          desc="100% = one full CPU core."),
    panel(L, "timeseries", "Memory by container", [target(mem, "{{name}}")], 24, 9, unit="bytes",
          desc="Working set (without reclaimable page cache)."),
    panel(L, "timeseries", "Network (↑ receive / ↓ transmit)", [
        target(f"sum by (name) (rate(container_network_receive_bytes_total{{{SEL}}}[$__rate_interval]))", "{{name}} rx", "A"),
        target(f"sum by (name) (rate(container_network_transmit_bytes_total{{{SEL}}}[$__rate_interval]))", "{{name}} tx", "B"),
    ], 12, 9, unit="Bps", overrides=negative_y(".* tx$")),
    panel(L, "timeseries", "Disk I/O (↑ read / ↓ write)", [
        target(f"sum by (name) (rate(container_fs_reads_bytes_total{{{SEL}}}[$__rate_interval]))", "{{name}} read", "A"),
        target(f"sum by (name) (rate(container_fs_writes_bytes_total{{{SEL}}}[$__rate_interval]))", "{{name}} write", "B"),
    ], 12, 9, unit="Bps", overrides=negative_y(".* write$")),
    panel(L, "table", "Containers now", [
        target(f"sum by (name, container_label_com_docker_compose_project, image) (rate(container_cpu_usage_seconds_total{{{SEL}}}[5m])) * 100", ref="A", instant=True, fmt="table"),
        target(f"sum by (name) (container_memory_working_set_bytes{{{SEL}}})", ref="B", instant=True, fmt="table"),
        target(f"max by (name) (container_spec_memory_limit_bytes{{{SEL}}})", ref="C", instant=True, fmt="table"),
        target(f"max by (name) (time() - container_start_time_seconds{{{SEL}}})", ref="D", instant=True, fmt="table"),
        target(f"max by (name) (container_health_state{{{SEL}}})", ref="E", instant=True, fmt="table"),
    ], 24, 10,
        transformations=[
            {"id": "joinByField", "options": {"byField": "name", "mode": "outer"}},
            {"id": "organize", "options": {
                "excludeByName": {"Time": True, "Time 1": True, "Time 2": True, "Time 3": True, "Time 4": True, "Time 5": True},
                "renameByName": {"name": "Container", "container_label_com_docker_compose_project": "Project", "image": "Image",
                                 "Value #A": "CPU (5m)", "Value #B": "Memory", "Value #C": "Memory limit",
                                 "Value #D": "Up for", "Value #E": "Health"},
                "indexByName": {"name": 0, "container_label_com_docker_compose_project": 1, "image": 2, "Value #E": 3,
                                "Value #A": 4, "Value #B": 5, "Value #C": 6, "Value #D": 7}}},
        ],
        options={"showHeader": True, "sortBy": [{"displayName": "CPU (5m)", "desc": True}]},
        overrides=[
            {"matcher": {"id": "byName", "options": "CPU (5m)"}, "properties": [{"id": "unit", "value": "percent"}, {"id": "decimals", "value": 1}]},
            {"matcher": {"id": "byName", "options": "Memory"}, "properties": [{"id": "unit", "value": "bytes"}]},
            {"matcher": {"id": "byName", "options": "Memory limit"}, "properties": [
                {"id": "unit", "value": "bytes"},
                {"id": "mappings", "value": [{"type": "value", "options": {"0": {"text": "none"}}}]}]},
            {"matcher": {"id": "byName", "options": "Up for"}, "properties": [{"id": "unit", "value": "s"}, {"id": "decimals", "value": 0}]},
            {"matcher": {"id": "byName", "options": "Health"}, "properties": [
                {"id": "mappings", "value": [{"type": "value", "options": {
                    "1": {"text": "healthy", "color": "green"}, "0": {"text": "unhealthy", "color": "red"},
                    "-1": {"text": "no check", "color": "text"}}}]},
                {"id": "custom.cellOptions", "value": {"type": "color-text"}}]},
        ]),
]
containers = dashboard(
    "kintsugi-containers", "Docker containers",
    "Per-container CPU, memory, network and disk I/O from cAdvisor. Kintsugi links here with ?var-container=<name>.",
    panels,
    [
        query_var("project", "Compose project", "label_values(container_last_seen, container_label_com_docker_compose_project)"),
        query_var("container", "Container", 'label_values(container_last_seen{container_label_com_docker_compose_project=~"$project"}, name)'),
    ],
    ["kintsugi", "docker"],
)

# ---------------------------------------------------------------- host
L = Layout()
FS = 'fstype!~"tmpfs|overlay|squashfs|nsfs|fuse.*|ramfs|devtmpfs", mountpoint!~"/(run|boot/efi)($|/).*"'
NET = 'device!~"lo|veth.*|docker.*|br-.*|virbr.*|vxlan.*"'
cpu_pct = '100 * (1 - avg(rate(node_cpu_seconds_total{mode="idle"}[$__rate_interval])))'
mem_pct = "100 * (1 - node_memory_MemAvailable_bytes / node_memory_MemTotal_bytes)"
panels = [
    panel(L, "gauge", "CPU", [target(cpu_pct, instant=True)], 4, 5, unit="percent", steps=[(None, "green"), (80, "orange"), (95, "red")]),
    panel(L, "gauge", "Memory", [target(mem_pct, instant=True)], 4, 5, unit="percent", steps=[(None, "green"), (85, "orange"), (95, "red")],
          desc="Used memory excluding reclaimable cache (MemAvailable). Kintsugi uses the same thresholds."),
    panel(L, "gauge", "Fullest disk", [target(f"max(100 * (1 - node_filesystem_avail_bytes{{{FS}}} / node_filesystem_size_bytes{{{FS}}}))", instant=True)], 4, 5,
          unit="percent", steps=[(None, "green"), (80, "orange"), (90, "red")]),
    panel(L, "stat", "Load (5 min) per CPU", [target('node_load5 / scalar(count(node_cpu_seconds_total{mode="idle"}))', instant=True)], 4, 5,
          defaults={"decimals": 2}, steps=[(None, "green"), (1, "orange"), (2, "red")]),
    panel(L, "stat", "CPUs / memory", [
        target('count(node_cpu_seconds_total{mode="idle"})', "CPUs", "A", instant=True),
        target("node_memory_MemTotal_bytes", "Memory", "B", instant=True),
    ], 4, 5, options={"reduceOptions": {"calcs": ["lastNotNull"]}, "colorMode": "none", "graphMode": "none", "textMode": "value_and_name"},
        overrides=[{"matcher": {"id": "byName", "options": "Memory"}, "properties": [{"id": "unit", "value": "bytes"}]}]),
    panel(L, "stat", "Uptime", [target("time() - node_boot_time_seconds", instant=True)], 4, 5, unit="s",
          options={"reduceOptions": {"calcs": ["lastNotNull"]}, "colorMode": "none", "graphMode": "none"}),
    panel(L, "timeseries", "CPU by mode", [
        target('100 * sum by (mode) (rate(node_cpu_seconds_total{mode!="idle"}[$__rate_interval])) / scalar(count(node_cpu_seconds_total{mode="idle"}))', "{{mode}}"),
    ], 12, 9, unit="percent", defaults={"custom": {"fillOpacity": 30, "lineWidth": 1, "showPoints": "never", "stacking": {"mode": "normal"}}, "max": 100}),
    panel(L, "timeseries", "Memory", [
        target("node_memory_MemTotal_bytes - node_memory_MemAvailable_bytes", "used", "A"),
        target("node_memory_MemAvailable_bytes - node_memory_MemFree_bytes", "cache (reclaimable)", "B"),
        target("node_memory_MemFree_bytes", "free", "C"),
        target("node_memory_SwapTotal_bytes - node_memory_SwapFree_bytes", "swap used", "D"),
    ], 12, 9, unit="bytes"),
    panel(L, "bargauge", "Disk usage", [
        target(f"100 * (1 - node_filesystem_avail_bytes{{{FS}}} / node_filesystem_size_bytes{{{FS}}})", "{{mountpoint}}", instant=True),
    ], 8, 9, unit="percent", steps=[(None, "green"), (80, "orange"), (90, "red")]),
    panel(L, "timeseries", "Disk I/O (↑ read / ↓ write)", [
        target('sum by (device) (rate(node_disk_read_bytes_total{device!~"loop.*|ram.*|dm-.*|sr.*"}[$__rate_interval]))', "{{device}} read", "A"),
        target('sum by (device) (rate(node_disk_written_bytes_total{device!~"loop.*|ram.*|dm-.*|sr.*"}[$__rate_interval]))', "{{device}} write", "B"),
    ], 8, 9, unit="Bps", overrides=negative_y(".* write$")),
    panel(L, "timeseries", "Network (↑ receive / ↓ transmit)", [
        target(f"rate(node_network_receive_bytes_total{{{NET}}}[$__rate_interval])", "{{device}} rx", "A"),
        target(f"rate(node_network_transmit_bytes_total{{{NET}}}[$__rate_interval])", "{{device}} tx", "B"),
    ], 8, 9, unit="Bps", overrides=negative_y(".* tx$")),
    panel(L, "timeseries", "Load average", [
        target("node_load1", "1m", "A"), target("node_load5", "5m", "B"), target("node_load15", "15m", "C"),
        target('count(node_cpu_seconds_total{mode="idle"})', "CPUs", "D"),
    ], 12, 8, overrides=[{"matcher": {"id": "byName", "options": "CPUs"}, "properties": [
        {"id": "custom.lineStyle", "value": {"fill": "dash", "dash": [10, 10]}}, {"id": "color", "value": {"mode": "fixed", "fixedColor": "red"}}]}]),
    panel(L, "timeseries", "Disk space free", [
        target(f"node_filesystem_avail_bytes{{{FS}}}", "{{mountpoint}}"),
    ], 12, 8, unit="bytes"),
]
host = dashboard("kintsugi-host", "Docker host", "Host CPU, memory, disks, network and load from node-exporter.", panels, [], ["kintsugi", "host"])

for name, d in (("containers.json", containers), ("host.json", host)):
    with open(f"{OUT}/{name}", "w") as f:
        json.dump(d, f, indent=2, ensure_ascii=False)
        f.write("\n")
print("ok")
