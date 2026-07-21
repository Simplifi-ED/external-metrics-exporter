#!/usr/bin/env bash
# Patch kind CoreDNS so external-looking e2e FQDNs resolve to in-cluster Services.
# Idempotent: replaces a marked hosts block between EME-E2E-HOSTS markers.
set -euo pipefail

NS_E2E="${NS_E2E:-e2e-real}"

payments_ip="$(kubectl -n "$NS_E2E" get svc mock-payments -o jsonpath='{.spec.clusterIP}')"
ratelimit_ip="$(kubectl -n "$NS_E2E" get svc mock-ratelimit -o jsonpath='{.spec.clusterIP}')"
pg_ip="$(kubectl -n "$NS_E2E" get svc e2e-postgres -o jsonpath='{.spec.clusterIP}')"
redis_ip="$(kubectl -n "$NS_E2E" get svc e2e-redis -o jsonpath='{.spec.clusterIP}')"

if [[ -z "$payments_ip" || -z "$ratelimit_ip" || -z "$pg_ip" || -z "$redis_ip" ]]; then
  echo "missing ClusterIP for e2e-real services" >&2
  exit 1
fi

echo "==> CoreDNS hosts:"
echo "    ${payments_ip}  api.mock-payments.example"
echo "    ${ratelimit_ip} api.mock-ratelimit.example"
echo "    ${pg_ip}        e2e-pg.postgres.database.azure.com"
echo "    ${redis_ip}     e2e-cache.redis.cache.windows.net"

python3 - "$payments_ip" "$ratelimit_ip" "$pg_ip" "$redis_ip" <<'PY'
import json, subprocess, sys, re

payments, ratelimit, pg, redis = sys.argv[1:5]
hosts_block = f"""    # EME-E2E-HOSTS-BEGIN
    hosts {{
       {payments} api.mock-payments.example
       {ratelimit} api.mock-ratelimit.example
       {pg} e2e-pg.postgres.database.azure.com
       {redis} e2e-cache.redis.cache.windows.net
       fallthrough
    }}
    # EME-E2E-HOSTS-END
"""

raw = subprocess.check_output(
    ["kubectl", "-n", "kube-system", "get", "configmap", "coredns", "-o", "json"],
    text=True,
)
cm = json.loads(raw)
corefile = cm["data"]["Corefile"]

# Remove previous marked block if present.
corefile = re.sub(
    r"\n?[ \t]*# EME-E2E-HOSTS-BEGIN.*?# EME-E2E-HOSTS-END\n?",
    "\n",
    corefile,
    flags=re.S,
)

# Insert hosts block before the forward plugin (kind uses 4-space indent).
if "\n    forward ." in corefile:
    corefile = corefile.replace("\n    forward .", "\n" + hosts_block + "    forward .", 1)
elif "\n    cache " in corefile:
    corefile = corefile.replace("\n    cache ", "\n" + hosts_block + "    cache ", 1)
else:
    corefile = corefile.rstrip() + "\n" + hosts_block + "\n"

cm["data"]["Corefile"] = corefile
subprocess.run(
    ["kubectl", "-n", "kube-system", "apply", "-f", "-"],
    input=json.dumps(cm),
    text=True,
    check=True,
)
print("CoreDNS ConfigMap updated")
PY

kubectl -n kube-system rollout restart deployment/coredns
kubectl -n kube-system rollout status deployment/coredns --timeout=120s

echo "==> verifying DNS from a throwaway pod"
kubectl -n "$NS_E2E" delete pod e2e-dnscheck --ignore-not-found >/dev/null 2>&1 || true
kubectl -n "$NS_E2E" run e2e-dnscheck --restart=Never --image=busybox:1.36 --command -- \
  sh -c 'nslookup api.mock-payments.example && nslookup e2e-pg.postgres.database.azure.com && nslookup e2e-cache.redis.cache.windows.net'
kubectl -n "$NS_E2E" wait --for=condition=Ready pod/e2e-dnscheck --timeout=60s 2>/dev/null || true
# busybox nslookup may exit non-zero on NXDOMAIN; wait for Succeeded/Failed
for _ in $(seq 1 30); do
  phase="$(kubectl -n "$NS_E2E" get pod e2e-dnscheck -o jsonpath='{.status.phase}' 2>/dev/null || true)"
  if [[ "$phase" == "Succeeded" || "$phase" == "Failed" ]]; then
    break
  fi
  sleep 1
done
kubectl -n "$NS_E2E" logs e2e-dnscheck || true
phase="$(kubectl -n "$NS_E2E" get pod e2e-dnscheck -o jsonpath='{.status.phase}')"
kubectl -n "$NS_E2E" delete pod e2e-dnscheck --ignore-not-found >/dev/null 2>&1 || true
if [[ "$phase" != "Succeeded" ]]; then
  echo "DNS check failed (phase=${phase})" >&2
  exit 1
fi
echo "DNS OK"
