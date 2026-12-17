"""Check Grafana's configured data sources for the exact trace emitted by the demo."""
import json
import sys
import time
from http.client import HTTPException
from urllib.parse import urlencode
from urllib.request import urlopen

base, trace = sys.argv[1:]
proxy = "/api/datasources/proxy/uid/"

def get(path, **params):
    query = "?" + urlencode(params) if params else ""
    with urlopen(base + path + query, timeout=4) as response:
        return json.load(response)

def validate():
    dashboard = get("/api/dashboards/uid/repasse")["dashboard"]
    if not dashboard["panels"]:
        return "dashboard"
    for query in ('repasse_operations_total{operation="split",result="committed"}',
                  'repasse_outbox_pending', 'repasse_dependency_up == 1', 'repasse_go_heap_bytes'):
        metrics = get(proxy + "prometheus/api/v1/query", query=query)
        if not metrics["data"]["result"]:
            return query
    logs = get(proxy + "loki/loki/api/v1/query_range",
               query='{service_name="repasse"} | trace_id="' + trace + '" | event_ref_hash != ""')
    if not logs["data"]["result"]:
        return "logs"
    body = get(proxy + "tempo/api/traces/" + trace)
    spans = set()
    for batch in body.get("batches", body.get("resourceSpans", [])):
        # Grafana's Tempo proxy may return the spans directly in a batch or
        # preserve the OTLP ResourceSpans/ScopeSpans nesting.
        spans.update(span.get("name", "") for span in batch.get("spans", []))
        scopes = batch.get("scopeSpans", batch.get("instrumentationLibrarySpans", []))
        spans.update(span.get("name", "") for scope in scopes
                     for span in scope.get("spans", []))
    required = {"demo", "sqs.consume", "split", "postgres.apply", "publish", "gateway"}
    if not required <= spans:
        return "traces missing spans: " + ", ".join(sorted(required - spans))
    return None

deadline = time.monotonic() + 90
while time.monotonic() < deadline:
    try:
        missing = validate()
        if not missing:
            print("OK Grafana, métricas, logs e trace", trace)
            break
    except (OSError, HTTPException, ValueError, KeyError) as error:
        missing = str(error)
    time.sleep(2)
else:
    sys.exit("Falha de observabilidade: " + missing)
