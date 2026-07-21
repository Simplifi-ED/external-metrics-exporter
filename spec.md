# External Dependency Observer

## 1. Purpose

The **External Dependency Observer** is a generic service responsible for discovering, correlating, monitoring and exposing the external infrastructure dependencies used by Kubernetes workloads.

The service automatically identifies:

* Azure resources used by workloads;
* external SaaS APIs;
* private endpoints;
* load balancers;
* databases;
* storage services;
* messaging services;
* caches;
* identity relationships;
* provider quotas;
* service tier limits;
* capacity constraints.

It enriches these dependencies with telemetry and produces normalized observability signals:

* RED:

  * Rate;
  * Errors;
  * Duration;
* USE:

  * Utilization;
  * Saturation;
  * Errors;
* Golden Signals:

  * Latency;
  * Traffic;
  * Errors;
  * Saturation;
* quota usage;
* capacity remaining;
* health state;
* dependency criticality;
* blast radius.

The service must operate without per-resource configuration.

---

# 2. Product goals

The service must answer the following questions:

```text
Which external resources are used by each Kubernetes workload?

Which workloads depend on a given external resource?

How healthy is each dependency?

How close is each resource to its technical or contractual limits?

Which workloads will be affected if a dependency becomes unavailable?

Which dependencies are only theoretically accessible, and which are actually used?

Which external dependency is responsible for a workload degradation?
```

---

# 3. Design principles

The service must be:

* generic;
* provider-extensible;
* multi-cluster;
* multi-subscription;
* multi-region;
* multi-tenant;
* read-only by default;
* configuration-light;
* dependency-driven;
* evidence-based;
* safe against metric cardinality explosion;
* resilient to partial provider failures;
* independent from a specific Kubernetes distribution;
* independent from a specific metrics backend;
* independent from a specific graph database.

The service must not require:

* one configuration file per resource;
* one exporter per Azure service;
* one dashboard per resource type;
* one manually maintained resource inventory;
* one manually declared mapping between workloads and dependencies.

---

# 4. Functional scope

## 4.1 Kubernetes resources

The initial version must support discovery of:

* Cluster;
* Namespace;
* Deployment;
* StatefulSet;
* DaemonSet;
* Job;
* CronJob;
* Pod;
* ReplicaSet;
* Service;
* ServiceAccount;
* ConfigMap;
* Secret reference;
* PersistentVolume;
* PersistentVolumeClaim;
* StorageClass;
* Ingress;
* Gateway;
* HTTPRoute;
* GRPCRoute;
* NetworkPolicy.

## 4.2 Azure resources

The initial version must support:

* Storage Account;
* Blob Storage;
* File Storage;
* Queue Storage;
* Table Storage;
* Azure Load Balancer;
* Public IP;
* Private Endpoint;
* Private DNS Zone;
* Virtual Network;
* Subnet;
* Network Interface;
* NAT Gateway;
* Application Gateway;
* Key Vault;
* PostgreSQL Flexible Server;
* Azure SQL Database;
* Azure SQL Managed Instance;
* Azure Cache for Redis;
* Service Bus;
* Event Hubs;
* Cosmos DB;
* Managed Identity;
* Federated Identity Credential;
* Role Assignment;
* AKS cluster;
* Log Analytics Workspace;
* Azure Container Registry.

## 4.3 External services

The service must support:

* generic HTTPS endpoints;
* generic TCP endpoints;
* third-party SaaS APIs;
* services identified by DNS;
* services identified through OpenTelemetry traces;
* services exposing rate-limit headers;
* services exposing usage APIs;
* services exposing quota APIs;
* services supported through provider adapters.

---

# 5. High-level architecture

```text
Kubernetes API
    |
    v
Kubernetes Discovery
    |
    +----------------------+
    |                      |
    v                      v
Identity Discovery     Configuration Analysis
    |                      |
    +-----------+----------+
                |
                v
Runtime Correlation
    |
    +----------------------+
    |                      |
    v                      v
DNS Observation       Network Flow Observation
    |                      |
    +-----------+----------+
                |
                v
Cloud Resource Resolution
    |
    +----------------------+
    |                      |
    v                      v
Azure Resource Graph   Azure ARM APIs
    |
    v
Dependency Graph
    |
    +----------------------+
    |                      |
    v                      v
Metrics Collection     Capacity and Quota Engine
    |
    +-----------+----------+
                |
                v
Signal Normalization
    |
    +-------------------------------+
    |               |               |
    v               v               v
Prometheus       OTLP Metrics     Event Bus
```

---

# 6. Core domain model

The service must maintain the following primary entities:

```text
Tenant
Cluster
Namespace
Workload
Pod
Identity
Endpoint
IP Address
DNS Record
Cloud Resource
External Provider
Metric Definition
Metric Sample
Capacity Limit
Quota
Dependency
Evidence
Health State
Normalized Signal
Incident
```

---

# 7. Dependency graph model

The minimum graph structure is:

```text
Tenant
  -> Cluster
    -> Namespace
      -> Workload
        -> Endpoint
          -> Cloud Resource
          -> External Service
```

The graph must support the following relationships:

```text
CLUSTER_CONTAINS_NAMESPACE
NAMESPACE_CONTAINS_WORKLOAD
WORKLOAD_OWNS_POD
WORKLOAD_USES_SERVICE_ACCOUNT
WORKLOAD_REFERENCES_CONFIG
WORKLOAD_REFERENCES_SECRET
WORKLOAD_MOUNTS_VOLUME
WORKLOAD_CALLS_ENDPOINT
ENDPOINT_RESOLVES_TO_IP
IP_BELONGS_TO_NETWORK_INTERFACE
NETWORK_INTERFACE_BELONGS_TO_PRIVATE_ENDPOINT
PRIVATE_ENDPOINT_TARGETS_RESOURCE
IDENTITY_FEDERATES_TO_MANAGED_IDENTITY
IDENTITY_HAS_ROLE_ASSIGNMENT
ROLE_ASSIGNMENT_GRANTS_ACCESS_TO_RESOURCE
WORKLOAD_USES_RESOURCE
WORKLOAD_USES_EXTERNAL_PROVIDER
RESOURCE_HAS_SKU
SKU_HAS_LIMIT
RESOURCE_HAS_METRIC
RESOURCE_DEPENDS_ON_RESOURCE
WORKLOAD_DEPENDS_ON_WORKLOAD
```

---

# 8. Evidence model

Every dependency relationship must be supported by one or more pieces of evidence.

Supported evidence types:

```text
declared
authorized
dns-observed
network-observed
trace-observed
storage-mounted
private-endpoint-resolved
provider-confirmed
manually-confirmed
manually-rejected
```

Each evidence record must contain:

```go
type Evidence struct {
    ID          string
    TenantID    string
    Type        string
    Source      string
    SubjectID   string
    ObjectID    string
    Attributes  map[string]string
    Confidence  float64
    FirstSeenAt time.Time
    LastSeenAt  time.Time
}
```

---

# 9. Dependency confidence model

The service must calculate a confidence score for each dependency.

Example default weights:

```text
declared                    0.30
authorized                  0.20
dns-observed                0.40
network-observed            0.60
trace-observed              0.70
storage-mounted             0.80
private-endpoint-resolved   0.70
provider-confirmed          0.90
manually-confirmed          1.00
manually-rejected          -1.00
```

The confidence engine must:

* combine independent evidence;
* avoid double-counting equivalent evidence;
* preserve raw evidence;
* support configurable thresholds;
* support manual override;
* support relationship expiration;
* support relationship reactivation.

Default classification:

```text
confidence >= 0.80    confirmed
confidence >= 0.50    active
confidence >= 0.20    candidate
confidence < 0.20     weak
manual rejection      rejected
```

---

# 10. Feature — Kubernetes workload discovery

```gherkin
Feature: Kubernetes workload discovery

  As a platform observer
  I want to discover Kubernetes workloads
  So that external dependencies can be associated with their consumers

  Background:
    Given the observer has read-only access to the Kubernetes API

  Scenario: Discover a Deployment
    Given a Deployment named "api-workload" exists in namespace "application"
    When the Kubernetes discovery cycle runs
    Then a workload entity named "api-workload" must be created
    And its kind must be "Deployment"
    And its namespace must be "application"
    And its cluster identifier must be recorded

  Scenario: Discover a StatefulSet
    Given a StatefulSet named "stateful-workload" exists
    When the Kubernetes discovery cycle runs
    Then a workload entity must be created
    And its kind must be "StatefulSet"

  Scenario: Discover a CronJob
    Given a CronJob named "scheduled-workload" exists
    When the Kubernetes discovery cycle runs
    Then a workload entity must be created
    And its kind must be "CronJob"

  Scenario: Associate pods with their owning Deployment
    Given a Pod is owned by a ReplicaSet
    And the ReplicaSet is owned by a Deployment
    When ownership resolution runs
    Then the Pod must be associated with the Deployment
    And the ReplicaSet must not be exposed as the primary workload

  Scenario: Associate pods with their owning StatefulSet
    Given a Pod is owned by a StatefulSet
    When ownership resolution runs
    Then the Pod must be associated with the StatefulSet

  Scenario: Detect a deleted workload
    Given a workload was previously discovered
    And the workload no longer exists
    When reconciliation runs
    Then the workload must be marked as inactive
    And its historical dependencies must be preserved
    And the deletion timestamp must be recorded

  Scenario: Ignore unsupported transient Kubernetes objects
    Given a Kubernetes object is not part of the supported resource list
    When discovery runs
    Then the object must not be represented as a primary workload
```

---

# 11. Feature — Configuration-based dependency discovery

```gherkin
Feature: Declared dependency discovery

  As a platform observer
  I want to inspect workload configuration
  So that declared external dependencies can be detected

  Scenario: Detect an Azure endpoint in an environment variable
    Given workload "api-workload" contains an environment variable
    And the value references "storage-account.blob.core.windows.net"
    When configuration analysis runs
    Then an endpoint entity must be created
    And a dependency relationship must be created
    And the evidence type must be "declared"

  Scenario: Detect an endpoint in a ConfigMap
    Given a workload references a ConfigMap
    And the ConfigMap contains "database.postgres.database.azure.com"
    When configuration analysis runs
    Then the endpoint must be associated with the workload
    And the evidence type must be "declared"

  Scenario: Detect an endpoint through a Secret reference
    Given a workload references a Secret key
    And only the Secret metadata is available
    When configuration analysis runs
    Then the Secret reference may be recorded
    But the Secret value must not be read

  Scenario: Detect a CSI-mounted resource
    Given a workload mounts a PersistentVolume
    And the PersistentVolume uses an Azure CSI driver
    When storage discovery runs
    Then the underlying cloud storage resource must be associated with the workload
    And the evidence type must be "storage-mounted"

  Scenario: Ignore unreferenced configuration
    Given a ConfigMap contains an external hostname
    And no workload references the ConfigMap
    When configuration analysis runs
    Then no workload dependency must be created
```

---

# 12. Feature — Secret safety

```gherkin
Feature: Secret protection

  As a security owner
  I want the observer to avoid collecting secret values
  So that monitoring cannot expose credentials

  Scenario: Do not read Kubernetes Secret values
    Given a workload references a Kubernetes Secret
    When the workload is analyzed
    Then the Secret name may be recorded
    And the referenced key names may be recorded
    But Secret values must not be read

  Scenario: Do not persist connection strings
    Given an endpoint is discovered from a connection string
    When the endpoint is extracted
    Then only the hostname, port and protocol may be retained
    And credentials must be discarded immediately

  Scenario: Redact sensitive log fields
    Given a provider API returns a sensitive token
    When an error is logged
    Then the token must not appear in the log

  Scenario: Reject unsafe debug mode
    Given debug logging is enabled
    When sensitive input is processed
    Then sensitive values must still be redacted
```

---

# 13. Feature — Workload Identity discovery

```gherkin
Feature: Workload Identity correlation

  As a platform observer
  I want to resolve Kubernetes identities to cloud identities
  So that authorized resources can be identified

  Scenario: Resolve a ServiceAccount to a Managed Identity
    Given a workload uses ServiceAccount "workload-identity"
    And the ServiceAccount is configured for Azure Workload Identity
    And a federated identity credential targets a Managed Identity
    When identity discovery runs
    Then the workload must be associated with the Managed Identity

  Scenario: Resolve a Managed Identity role assignment
    Given a Managed Identity has a role assignment on a Storage Account
    When RBAC discovery runs
    Then the Storage Account must be registered as an authorization candidate
    And the evidence type must be "authorized"

  Scenario: Resolve inherited role assignments
    Given a Managed Identity has access at subscription scope
    When RBAC discovery runs
    Then supported resources in that subscription may be authorization candidates
    But none must be classified as confirmed without additional evidence

  Scenario: Preserve least privilege information
    Given a role assignment grants read access only
    When the role assignment is recorded
    Then the assigned role name and scope must be preserved

  Scenario: Handle unresolved identities
    Given a ServiceAccount contains incomplete Workload Identity annotations
    When identity discovery runs
    Then the identity relationship must be marked unresolved
    And the discovery cycle must continue
```

---

# 14. Feature — DNS observation

```gherkin
Feature: DNS dependency observation

  As a platform observer
  I want to observe DNS queries from workloads
  So that external endpoints can be mapped to consumers

  Scenario: Observe a DNS query
    Given a Pod owned by workload "api-workload" resolves "service.example.com"
    When the DNS event is processed
    Then an endpoint entity must be created
    And a DNS evidence record must be created
    And the evidence type must be "dns-observed"

  Scenario: Correlate DNS query with connection
    Given a workload resolves "service.example.com" to "10.0.10.12"
    And the workload connects to "10.0.10.12"
    When DNS and network events are correlated
    Then the endpoint must be associated with the IP
    And both DNS and network evidence must be attached

  Scenario: Handle multiple IPs
    Given a hostname resolves to multiple IP addresses
    When DNS observation runs
    Then all observed IP addresses must be associated with the endpoint

  Scenario: Handle DNS changes
    Given a hostname previously resolved to one IP
    And now resolves to another IP
    When DNS reconciliation runs
    Then the new IP must become active
    And the previous IP association must be retained historically

  Scenario: Expire stale DNS evidence
    Given a DNS relationship has not been observed beyond its retention period
    When evidence expiration runs
    Then the evidence must be marked inactive
```

---

# 15. Feature — Runtime network flow observation

```gherkin
Feature: Runtime network flow observation

  As a platform observer
  I want to observe outbound network connections
  So that actively used dependencies can be detected

  Background:
    Given network events are received from an eBPF or runtime telemetry source

  Scenario: Associate an outbound connection with a workload
    Given a Pod connects to destination IP "10.0.20.15"
    When the event is processed
    Then the source Pod must be resolved
    And its owner workload must be resolved
    And a network-observed dependency must be created

  Scenario: Aggregate pod connections at workload level
    Given multiple replicas of the same workload connect to the same endpoint
    When connection aggregation runs
    Then one workload-to-endpoint relationship must be maintained
    And pod-level evidence must remain available

  Scenario: Record destination port
    Given a workload connects to port 443
    When the network event is processed
    Then the endpoint protocol and port must be recorded

  Scenario: Record first-seen and last-seen timestamps
    Given a dependency is observed repeatedly
    When new events are processed
    Then the first-seen timestamp must remain unchanged
    And the last-seen timestamp must be updated

  Scenario: Expire inactive runtime relationships
    Given a network dependency has not been observed during the expiration window
    When reconciliation runs
    Then the relationship must be marked inactive
    And historical evidence must be preserved

  Scenario: Handle unsupported network events
    Given a network event cannot be mapped to a Pod
    When the event is processed
    Then the event must be counted as unresolved
    And the collection pipeline must continue
```

---

# 16. Feature — Private Endpoint resolution

```gherkin
Feature: Azure Private Endpoint resolution

  As a platform observer
  I want to map private IPs to Azure resources
  So that private service dependencies can be identified

  Scenario: Resolve an IP to a network interface
    Given destination IP "10.0.20.15" belongs to an Azure network interface
    When Azure network resolution runs
    Then the network interface must be identified

  Scenario: Resolve a network interface to a Private Endpoint
    Given a network interface belongs to a Private Endpoint
    When topology resolution runs
    Then the Private Endpoint must be identified

  Scenario: Resolve a Private Endpoint to its target resource
    Given the Private Endpoint targets a Storage Account
    When Private Endpoint resolution runs
    Then the target Azure resource ID must be resolved
    And the target subresource must be recorded

  Scenario: Preserve full topology
    Given a workload accesses a resource through a Private Endpoint
    When the graph is updated
    Then the following relationships must exist:
      | source            | relationship                       | target            |
      | workload          | WORKLOAD_CALLS_ENDPOINT             | endpoint          |
      | endpoint          | ENDPOINT_RESOLVES_TO_IP             | private-ip        |
      | private-ip        | IP_BELONGS_TO_NETWORK_INTERFACE     | network-interface |
      | network-interface | BELONGS_TO_PRIVATE_ENDPOINT         | private-endpoint  |
      | private-endpoint  | PRIVATE_ENDPOINT_TARGETS_RESOURCE   | cloud-resource    |

  Scenario: Handle unresolved private IP
    Given a private IP cannot be mapped to an Azure resource
    When resolution runs
    Then the endpoint must remain registered
    And the resource type must remain unresolved
    And no resource association must be fabricated
```

---

# 17. Feature — Azure resource inventory

```gherkin
Feature: Azure resource inventory

  As a platform observer
  I want to inventory accessible Azure resources
  So that runtime endpoints can be enriched

  Background:
    Given the observer has read-only access to one or more Azure scopes

  Scenario: Discover supported resources
    Given supported Azure resources exist
    When the inventory cycle runs
    Then each resource must be registered with:
      | field           |
      | resource ID     |
      | resource type   |
      | name            |
      | subscription ID |
      | resource group  |
      | region          |
      | SKU             |
      | tags            |

  Scenario: Discover resources across subscriptions
    Given the observer has access to multiple subscriptions
    When inventory discovery runs
    Then resources from all accessible subscriptions must be discovered

  Scenario: Refresh resource metadata
    Given a resource changes region metadata, tags or SKU
    When the inventory cycle runs
    Then the current metadata must be updated
    And previous values must remain available in history

  Scenario: Detect a deleted resource
    Given a resource was previously discovered
    And it no longer exists
    When reconciliation runs
    Then the resource must be marked deleted
    And historical dependencies must be preserved

  Scenario: Continue after an inaccessible subscription
    Given one subscription is inaccessible
    And another subscription is accessible
    When discovery runs
    Then accessible resources must still be processed
    And the inaccessible scope must be reported separately
```

---

# 18. Feature — Cluster infrastructure discovery

```gherkin
Feature: Cluster infrastructure discovery

  As a platform observer
  I want to discover infrastructure directly supporting a Kubernetes cluster
  So that cluster-level dependencies are visible

  Scenario: Discover the cluster Load Balancer
    Given a Kubernetes cluster uses an Azure Load Balancer
    When cluster topology discovery runs
    Then the Load Balancer must be associated with the cluster

  Scenario: Discover public IP resources
    Given a cluster Load Balancer uses public IP resources
    When topology discovery runs
    Then the public IP resources must be associated with the Load Balancer

  Scenario: Discover cluster subnets
    Given cluster nodes use one or more Azure subnets
    When topology discovery runs
    Then the subnets must be associated with the cluster

  Scenario: Discover NAT Gateway
    Given a cluster subnet uses a NAT Gateway
    When topology discovery runs
    Then the NAT Gateway must be associated with the subnet
    And with the cluster egress path

  Scenario: Discover Application Gateway
    Given ingress traffic uses an Application Gateway
    When topology discovery runs
    Then the Application Gateway must be represented
    And its relationship with the cluster ingress path must be recorded
```

---

# 19. Feature — Active dependency classification

```gherkin
Feature: Active dependency classification

  As a platform observer
  I want to distinguish actual dependencies from possible dependencies
  So that monitoring remains accurate

  Scenario: Confirm with runtime evidence
    Given a workload has network-observed evidence for a resource
    When confidence evaluation runs
    Then the dependency must be classified as active

  Scenario: Confirm with multiple independent evidence sources
    Given a dependency is declared
    And authorized
    And DNS-observed
    When confidence evaluation runs
    Then the combined confidence must exceed the active threshold

  Scenario: Keep RBAC-only dependency as candidate
    Given a workload identity can access a resource
    But no runtime or configuration evidence exists
    When confidence evaluation runs
    Then the dependency must remain a candidate

  Scenario: Reject a false-positive relationship
    Given an operator rejects a discovered relationship
    When reconciliation runs
    Then the relationship must remain rejected
    And it must not appear in active dependency views

  Scenario: Reactivate a dependency with new evidence
    Given a dependency was inactive
    And new runtime evidence appears
    When confidence evaluation runs
    Then the dependency may become active again
```

---

# 20. Feature — Metric definition discovery

```gherkin
Feature: Azure metric definition discovery

  As a platform observer
  I want to discover metrics dynamically
  So that resource-specific metric configuration is unnecessary

  Scenario: Discover metrics for an active resource
    Given an active Azure resource exposes Azure Monitor metrics
    When metric definition discovery runs
    Then supported metric names must be recorded
    And supported aggregations must be recorded
    And supported dimensions must be recorded
    And units must be recorded

  Scenario: Cache metric definitions
    Given metric definitions were previously retrieved
    And the cache has not expired
    When collection runs
    Then cached definitions must be reused

  Scenario: Refresh expired definitions
    Given the definition cache has expired
    When metric discovery runs
    Then definitions must be refreshed

  Scenario: Handle unsupported resources
    Given a resource exposes no Azure Monitor metrics
    When metric discovery runs
    Then the resource must remain in the graph
    And its telemetry status must be "unsupported"

  Scenario: Handle partial metric definition failure
    Given one metric definition request fails
    When discovery runs
    Then other resources must continue to be processed
```

---

# 21. Feature — Metric collection

```gherkin
Feature: Azure metric collection

  As a platform observer
  I want to collect metrics for active dependencies
  So that their health can be evaluated

  Scenario: Collect metrics for an active dependency
    Given a resource is an active dependency
    And metric definitions are available
    When collection runs
    Then supported metrics must be queried
    And the collection timestamp must be recorded

  Scenario: Skip candidate-only resources
    Given a resource is only an authorization candidate
    When collection runs
    Then its metrics must not be collected by default

  Scenario: Batch compatible resources
    Given multiple active resources belong to the same region and subscription
    When collection runs
    Then compatible resources must be grouped into batch requests

  Scenario: Respect batch size
    Given more resources exist than the configured batch size
    When requests are built
    Then no batch may exceed the configured limit

  Scenario: Handle provider throttling
    Given Azure returns a throttling response
    When the response is processed
    Then exponential backoff must be applied
    And the throttling must be exposed as an internal metric
    And the entire cycle must not fail

  Scenario: Handle partial batch failure
    Given a batch contains multiple resources
    And some resources fail
    When the batch response is processed
    Then successful results must be retained
    And failed resources must be retried independently

  Scenario: Preserve last known data
    Given current collection fails
    And previous valid samples exist
    When health evaluation runs
    Then the last known samples may remain available
    And their age must be exposed
```

---

# 22. Feature — Metric cardinality control

```gherkin
Feature: Metric cardinality control

  As a platform operator
  I want to control exported series cardinality
  So that the metrics backend remains stable

  Scenario: Reject a high-cardinality dimension
    Given a metric exposes dimension "ClientIPAddress"
    And the dimension is classified as high cardinality
    When series are generated
    Then the dimension must not be exported as a label

  Scenario: Reject request identifiers
    Given a dimension contains request IDs
    When series are generated
    Then the dimension must be dropped

  Scenario: Preserve approved dimensions
    Given a metric exposes "OperationName" and "ResponseType"
    And both are approved for the resource profile
    When series are generated
    Then both dimensions must be preserved

  Scenario: Enforce a per-resource series budget
    Given a resource would exceed its series budget
    When series generation runs
    Then excess series must be dropped deterministically
    And the resource must be marked cardinality-limited

  Scenario: Enforce a global series budget
    Given the global series limit is reached
    When additional series are generated
    Then lower-priority series must be dropped
    And critical signals must be preserved

  Scenario: Avoid raw cloud resource IDs as labels
    Given a metric belongs to a cloud resource
    When it is exported
    Then a stable short identifier must be used
    And the full resource ID must remain in metadata storage
```

---

# 23. Feature — Capacity catalog

```gherkin
Feature: Capacity catalog

  As a platform operator
  I want to know effective resource limits
  So that saturation can be calculated correctly

  Scenario: Resolve limits from resource SKU
    Given a resource has a known SKU
    And the capacity catalog supports that SKU
    When enrichment runs
    Then supported limits must be attached to the resource

  Scenario: Record limit metadata
    Given a limit is attached to a resource
    Then the following metadata must be preserved:
      | field            |
      | limit name       |
      | value            |
      | unit             |
      | source           |
      | effective date   |
      | verification date|
      | confidence       |

  Scenario: Update limits after a SKU change
    Given a resource changes SKU
    When enrichment runs
    Then current limits must be replaced
    And historical limits must remain available

  Scenario: Distinguish hard and soft limits
    Given a provider-enforced limit exists
    And an operator threshold exists
    When limits are evaluated
    Then the provider limit must be marked hard
    And the operator threshold must be marked soft

  Scenario: Preserve unknown limits
    Given a supported limit cannot be determined
    When enrichment runs
    Then the limit must be marked unknown
    And no synthetic value must be invented

  Scenario: Prefer tenant-specific quota data
    Given a static catalog limit exists
    And a provider API returns a tenant-specific limit
    When enrichment runs
    Then the provider API value must take precedence
```

---

# 24. Feature — Quota discovery

```gherkin
Feature: Quota discovery

  As a platform operator
  I want to discover effective quotas
  So that exhaustion can be detected before rejection

  Scenario: Retrieve a provider quota
    Given a provider exposes a quota API
    When quota collection runs
    Then current usage must be retrieved
    And effective quota must be retrieved
    And reset information must be recorded when available

  Scenario: Calculate quota utilization
    Given current usage is 8000
    And the effective quota is 10000
    When quota evaluation runs
    Then utilization must equal 0.80
    And remaining quota must equal 0.20

  Scenario: Handle an unknown quota
    Given no provider quota can be retrieved
    When quota evaluation runs
    Then quota status must be "unknown"
    And no remaining ratio must be fabricated

  Scenario: Handle quota reset
    Given a quota resets periodically
    And the reset timestamp is known
    When quota evaluation runs
    Then the reset timestamp must be exposed

  Scenario: Detect provider rejection
    Given the provider rejects requests due to quota exhaustion
    When telemetry is processed
    Then the dependency must be marked critical
    And the reason must be "hard-quota-exceeded"
```

---

# 25. Feature — RED normalization

```gherkin
Feature: RED signal normalization

  As a service owner
  I want external dependency telemetry normalized into RED signals
  So that different resource types can be compared

  Scenario: Normalize request rate
    Given a resource exposes operation count metrics
    When RED normalization runs
    Then an external dependency request rate must be produced

  Scenario: Normalize errors
    Given a resource exposes failed operation metrics
    When RED normalization runs
    Then an external dependency error rate must be produced

  Scenario: Normalize latency
    Given a resource exposes latency metrics
    When RED normalization runs
    Then an external dependency duration metric must be produced
    And its unit must be seconds

  Scenario: Select the preferred latency source
    Given multiple latency metrics exist
    When normalization runs
    Then the selected Golden Signal latency source must follow the resource profile

  Scenario: Mark unsupported latency
    Given a resource exposes no meaningful latency metric
    When normalization runs
    Then latency must be marked unsupported
    And no zero-valued latency metric must be created
```

---

# 26. Feature — USE normalization

```gherkin
Feature: USE signal normalization

  As a platform operator
  I want capacity signals normalized into USE
  So that saturation can be evaluated consistently

  Scenario: Calculate utilization
    Given observed usage is 700
    And the effective limit is 1000
    When USE normalization runs
    Then utilization must equal 0.70

  Scenario: Calculate remaining capacity
    Given utilization is 0.70
    When capacity evaluation runs
    Then remaining capacity must equal 0.30

  Scenario: Calculate storage saturation
    Given used storage is 800 gigabytes
    And provisioned storage is 1000 gigabytes
    When USE normalization runs
    Then saturation must equal 0.80

  Scenario: Detect throttling as saturation
    Given the provider reports throttling
    When USE normalization runs
    Then saturation must be considered present
    And the reason must include "provider-throttling"

  Scenario: Avoid division by zero
    Given the effective limit is zero or unknown
    When USE normalization runs
    Then no ratio must be generated
    And the signal status must be "limit-unknown"
```

---

# 27. Feature — Golden Signals

```gherkin
Feature: Golden Signal generation

  As a service owner
  I want Golden Signals for each dependency
  So that dependency health can be assessed consistently

  Scenario: Generate complete Golden Signals
    Given traffic, error, latency and capacity signals exist
    When Golden Signal generation runs
    Then traffic must be generated
    And errors must be generated
    And latency must be generated
    And saturation must be generated

  Scenario: Generate partial Golden Signals
    Given only traffic and error signals exist
    When Golden Signal generation runs
    Then traffic and errors must be generated
    And latency and saturation must be marked unsupported

  Scenario: Reuse resource signals across workloads
    Given multiple workloads depend on the same resource
    When workload views are generated
    Then the same resource signals must be referenced
    And raw provider metrics must not be collected multiple times

  Scenario: Preserve signal freshness
    Given a signal was generated from provider data
    When it is exposed
    Then its source timestamp and processing timestamp must be included
```

---

# 28. Feature — Azure Storage observation

```gherkin
Feature: Azure Storage observation

  As a service owner
  I want Azure Storage resources monitored
  So that storage dependencies can be included in workload health

  Scenario: Monitor transaction traffic
    Given transaction count metrics are available
    When normalization runs
    Then transaction rate must be exposed as traffic

  Scenario: Monitor availability
    Given availability metrics are available
    When normalization runs
    Then availability must be exposed as a health signal

  Scenario: Monitor errors
    Given response categories include failed operations
    When normalization runs
    Then failed operations must contribute to error rate

  Scenario: Monitor latency
    Given server latency and end-to-end latency are available
    When normalization runs
    Then both raw metrics may be retained
    And one must be selected as the Golden Signal latency

  Scenario: Monitor capacity
    Given throughput, IOPS or storage limits are known
    When capacity evaluation runs
    Then corresponding saturation ratios must be calculated
```

---

# 29. Feature — Azure Load Balancer observation

```gherkin
Feature: Azure Load Balancer observation

  As a platform operator
  I want Load Balancer health and capacity monitored
  So that cluster network degradation is visible

  Scenario: Discover backend pools
    Given a Load Balancer is associated with a cluster
    When topology discovery runs
    Then backend pools must be recorded

  Scenario: Discover health probes
    Given a Load Balancer has health probes
    When topology discovery runs
    Then health probe configuration must be recorded

  Scenario: Detect unhealthy backends
    Given health probe metrics report unhealthy backends
    When health evaluation runs
    Then the Load Balancer must be marked degraded

  Scenario: Detect SNAT exhaustion risk
    Given SNAT capacity information is available
    And remaining SNAT capacity is below threshold
    When capacity evaluation runs
    Then a saturation warning must be generated
    And the reason must be "snat-capacity"

  Scenario: Avoid fabricated latency
    Given no request latency metric exists
    When Golden Signals are generated
    Then latency must be marked unsupported
```

---

# 30. Feature — Database observation

```gherkin
Feature: Database resource observation

  As a service owner
  I want database dependencies monitored
  So that application health includes database capacity and performance

  Scenario: Monitor active connections
    Given active connection metrics are available
    And the connection limit is known
    When USE normalization runs
    Then connection utilization must be calculated

  Scenario: Monitor CPU utilization
    Given CPU metrics are available
    When USE normalization runs
    Then CPU utilization must be exposed

  Scenario: Monitor storage saturation
    Given used storage and provisioned storage are available
    When USE normalization runs
    Then storage saturation must be calculated

  Scenario: Monitor failed connections
    Given failed connection metrics are available
    When RED normalization runs
    Then failed connections must contribute to the error signal

  Scenario: Monitor query latency when available
    Given a supported database exposes latency metrics
    When RED normalization runs
    Then duration must be generated
```

---

# 31. Feature — Cache observation

```gherkin
Feature: Cache resource observation

  As a service owner
  I want cache dependencies monitored
  So that memory and connection saturation are visible

  Scenario: Monitor memory utilization
    Given used memory and effective memory limit are available
    When USE normalization runs
    Then memory utilization must be calculated

  Scenario: Monitor connection utilization
    Given connected client count and maximum connection count are known
    When USE normalization runs
    Then connection utilization must be calculated

  Scenario: Monitor evictions
    Given eviction metrics are available
    When health evaluation runs
    Then evictions must contribute to degradation

  Scenario: Monitor operation rate
    Given operation count metrics are available
    When RED normalization runs
    Then request rate must be produced

  Scenario: Monitor latency where supported
    Given operation latency metrics exist
    When RED normalization runs
    Then request duration must be produced
```

---

# 32. Feature — Messaging service observation

```gherkin
Feature: Messaging service observation

  As a service owner
  I want messaging dependencies monitored
  So that throughput, backlog and failures are visible

  Scenario: Monitor incoming message rate
    Given incoming message metrics are available
    When RED normalization runs
    Then incoming message rate must be exposed

  Scenario: Monitor outgoing message rate
    Given outgoing message metrics are available
    When RED normalization runs
    Then outgoing message rate must be exposed

  Scenario: Monitor dead-letter messages
    Given dead-letter metrics are available
    When health evaluation runs
    Then dead-letter growth must contribute to degradation

  Scenario: Monitor active backlog
    Given active message count is available
    And capacity or business thresholds are configured
    When USE normalization runs
    Then queue saturation must be calculated

  Scenario: Monitor provider throttling
    Given the messaging provider throttles operations
    When telemetry is processed
    Then saturation must be marked present
```

---

# 33. Feature — External provider discovery

```gherkin
Feature: External provider discovery

  As a service owner
  I want third-party services discovered
  So that external SaaS dependencies are visible

  Scenario: Discover a generic HTTPS provider
    Given a workload connects to "api.vendor.example"
    When runtime discovery runs
    Then an external endpoint must be created
    And the provider type must initially be "generic-https"

  Scenario: Match a known provider
    Given an endpoint matches a known provider domain
    When provider matching runs
    Then the provider identity must be assigned
    And a provider adapter must be selected when available

  Scenario: Preserve unknown providers
    Given an endpoint does not match a known provider
    When provider matching runs
    Then the endpoint must remain visible
    And its provider type must remain generic

  Scenario: Merge equivalent provider endpoints
    Given multiple hostnames belong to the same provider account
    When provider reconciliation runs
    Then they may be grouped under one provider entity
    And endpoint-level relationships must remain available
```

---

# 34. Feature — External provider telemetry

```gherkin
Feature: External provider telemetry

  As a service owner
  I want telemetry for third-party dependencies
  So that provider failures and limits are visible

  Scenario: Collect passive RED signals
    Given no provider API credentials are configured
    And OpenTelemetry or runtime telemetry is available
    When telemetry is processed
    Then request rate may be generated
    And error rate may be generated
    And request duration may be generated

  Scenario: Extract rate-limit headers
    Given a provider response contains rate-limit headers
    When response metadata is processed
    Then the limit must be extracted
    And the remaining value must be extracted
    And the reset timestamp must be extracted when present

  Scenario: Collect provider usage through an adapter
    Given a provider adapter has read-only access
    When provider collection runs
    Then account usage must be collected
    And contractual limits must be collected
    And provider health may be collected

  Scenario: Handle unavailable provider API
    Given a provider usage API is unavailable
    When provider collection runs
    Then passive telemetry must continue
    And the provider API failure must not stop other providers
```

---

# 35. Feature — Provider adapter contract

```gherkin
Feature: Provider adapter extensibility

  As a platform developer
  I want providers implemented through adapters
  So that support can be extended without changing core discovery logic

  Scenario: Match an endpoint
    Given an adapter supports a provider domain
    When endpoint matching runs
    Then the adapter must identify supported endpoints

  Scenario: Fetch usage
    Given an adapter supports usage collection
    When collection runs
    Then usage values must be returned in a normalized structure

  Scenario: Fetch limits
    Given an adapter supports quota discovery
    When collection runs
    Then provider limits must be returned

  Scenario: Fetch provider health
    Given an adapter supports health information
    When collection runs
    Then provider health must be returned

  Scenario: Declare unsupported capabilities
    Given an adapter cannot retrieve quota data
    When capabilities are queried
    Then quota support must be reported as unavailable
```

Reference interface:

```go
type ProviderAdapter interface {
    Name() string
    Match(ctx context.Context, endpoint Endpoint) (bool, error)
    Capabilities() ProviderCapabilities
    DiscoverAccount(ctx context.Context, endpoint Endpoint) (*ProviderAccount, error)
    FetchUsage(ctx context.Context, account ProviderAccount) ([]UsageMetric, error)
    FetchLimits(ctx context.Context, account ProviderAccount) ([]CapacityLimit, error)
    FetchHealth(ctx context.Context, account ProviderAccount) (*ProviderHealth, error)
}
```

---

# 36. Feature — Health evaluation

```gherkin
Feature: Dependency health evaluation

  As a service owner
  I want a normalized health state
  So that dependencies can be compared and prioritized

  Scenario: Mark a healthy dependency
    Given all available signals are within healthy thresholds
    When health evaluation runs
    Then status must be "healthy"

  Scenario: Mark a degraded dependency
    Given one or more warning thresholds are exceeded
    And no hard failure exists
    When health evaluation runs
    Then status must be "degraded"

  Scenario: Mark a critical dependency
    Given requests are rejected due to capacity or availability failure
    When health evaluation runs
    Then status must be "critical"

  Scenario: Mark an unknown dependency
    Given telemetry is missing or stale
    When health evaluation runs
    Then status must be "unknown"
    And the dependency must not be reported as healthy

  Scenario: Include contributing reasons
    Given a dependency is degraded
    When health is returned
    Then contributing signals must be included
    And evaluated thresholds must be included

  Scenario: Support resource-specific profiles
    Given a resource type has a dedicated health profile
    When evaluation runs
    Then the dedicated profile must be used
```

---

# 37. Feature — Threshold management

```gherkin
Feature: Threshold management

  As a platform operator
  I want thresholds managed globally and by resource profile
  So that per-resource configuration remains unnecessary

  Scenario: Apply a global default threshold
    Given no resource-specific threshold exists
    When health evaluation runs
    Then the global default threshold must be used

  Scenario: Apply a resource-type threshold
    Given a threshold exists for a specific resource type
    When health evaluation runs
    Then the resource-type threshold must override the global default

  Scenario: Apply a tenant override
    Given a tenant-specific threshold exists
    When health evaluation runs
    Then the tenant override must take precedence

  Scenario: Apply a workload criticality override
    Given a critical workload depends on a resource
    When alert severity is calculated
    Then workload criticality may increase the alert severity

  Scenario: Preserve evaluated threshold metadata
    Given a health state is generated
    Then the threshold source and value must be recorded
```

---

# 38. Feature — Blast radius

```gherkin
Feature: Blast radius evaluation

  As an incident responder
  I want to identify affected workloads
  So that dependency incidents can be prioritized

  Scenario: List directly dependent workloads
    Given multiple workloads depend on a resource
    When blast radius is queried
    Then all active direct dependencies must be returned

  Scenario: Include transitive dependencies
    Given workload A depends on workload B
    And workload B depends on resource C
    When blast radius for resource C is calculated
    Then workload B must be returned as directly affected
    And workload A must be returned as transitively affected

  Scenario: Exclude rejected dependencies
    Given a dependency was manually rejected
    When blast radius is calculated
    Then the rejected relationship must not be included

  Scenario: Include confidence
    Given blast radius results contain discovered relationships
    Then each result must include relationship confidence

  Scenario: Include criticality
    Given affected workloads have criticality metadata
    When blast radius is returned
    Then workloads must be sortable by criticality

  Scenario: Include affected clusters
    Given a resource is shared across clusters
    When blast radius is queried
    Then all affected clusters must be returned
```

---

# 39. Feature — Prometheus exposition

```gherkin
Feature: Prometheus metric exposition

  As a metrics backend
  I want normalized dependency metrics
  So that they can be stored and queried

  Scenario: Expose normalized signals
    Given normalized dependency signals exist
    When the metrics endpoint is scraped
    Then the following metrics must be available:
      | metric                                    |
      | omnivya_dependency_requests_total        |
      | omnivya_dependency_errors_total          |
      | omnivya_dependency_latency_seconds       |
      | omnivya_dependency_utilization_ratio     |
      | omnivya_dependency_saturation_ratio      |
      | omnivya_dependency_capacity_remaining    |
      | omnivya_dependency_quota_remaining_ratio |
      | omnivya_dependency_health                |

  Scenario: Expose dependency metadata labels
    Given a dependency is associated with a workload
    When metrics are exported
    Then supported labels must include:
      | label               |
      | tenant_id           |
      | cluster             |
      | namespace           |
      | workload            |
      | workload_kind       |
      | dependency_id       |
      | dependency_type     |
      | dependency_provider |
      | region              |

  Scenario: Avoid duplicate provider collection
    Given multiple workloads depend on one resource
    When metrics are collected
    Then provider metrics must be collected once
    And workload-specific series must be derived from graph relationships

  Scenario: Expose stale data age
    Given a metric sample is older than expected
    When metrics are exported
    Then sample age must be exposed
```

---

# 40. Feature — OTLP export

```gherkin
Feature: OTLP metric export

  As an OpenTelemetry backend
  I want normalized dependency signals exported through OTLP
  So that the service is not tied to Prometheus

  Scenario: Export normalized metrics through OTLP
    Given OTLP export is enabled
    When signals are generated
    Then signals must be sent through OTLP metrics

  Scenario: Preserve resource attributes
    Given a signal belongs to an external dependency
    When exported through OTLP
    Then tenant, cluster, workload and dependency attributes must be preserved

  Scenario: Handle OTLP backend failure
    Given the OTLP backend is unavailable
    When export runs
    Then bounded retries must be applied
    And the service must not consume unbounded memory
```

---

# 41. Feature — Event publication

```gherkin
Feature: Dependency event publication

  As a downstream graph or incident system
  I want dependency lifecycle events
  So that state changes can be processed asynchronously

  Scenario: Publish dependency discovery
    Given a new active dependency is discovered
    When reconciliation completes
    Then a dependency discovered event must be published

  Scenario: Publish dependency confirmation
    Given a candidate dependency becomes confirmed
    When confidence evaluation runs
    Then a dependency confirmed event must be published

  Scenario: Publish dependency deactivation
    Given an active dependency becomes inactive
    When reconciliation runs
    Then a dependency inactive event must be published

  Scenario: Publish health change
    Given a dependency changes from healthy to degraded
    When health evaluation runs
    Then a health changed event must be published

  Scenario: Avoid duplicate events
    Given dependency state has not changed
    When another evaluation runs
    Then no duplicate state-change event must be published

  Scenario: Retry event publication
    Given the event bus is temporarily unavailable
    When publication fails
    Then the event must be retained for retry
```

---

# 42. Business events

```text
observer.cluster.discovered
observer.cluster.updated
observer.cluster.deleted

observer.workload.discovered
observer.workload.updated
observer.workload.deleted

observer.resource.discovered
observer.resource.updated
observer.resource.deleted

observer.endpoint.discovered
observer.endpoint.updated
observer.endpoint.inactive

observer.dependency.discovered
observer.dependency.confirmed
observer.dependency.rejected
observer.dependency.inactive

observer.resource.health_changed
observer.resource.saturation_warning
observer.resource.quota_warning
observer.resource.quota_exhausted

observer.discovery.failed
observer.collection.failed
observer.export.failed
```

Example event:

```json
{
  "eventType": "observer.resource.health_changed",
  "tenantId": "tenant-id",
  "resourceId": "resource-id",
  "previousStatus": "healthy",
  "currentStatus": "degraded",
  "reasons": [
    {
      "signal": "saturation",
      "value": 0.87,
      "threshold": 0.80
    }
  ],
  "occurredAt": "2026-07-16T08:30:00Z"
}
```

---

# 43. Feature — Query API

```gherkin
Feature: Dependency query API

  As an authorized consumer
  I want to query dependency data
  So that dashboards and incident tooling can use it

  Scenario: Query dependencies by workload
    Given a workload has active dependencies
    When the workload dependency endpoint is queried
    Then all active dependencies must be returned

  Scenario: Include dependency evidence
    Given a dependency is returned
    Then its confidence and evidence must be included

  Scenario: Query workloads by dependency
    Given a resource has dependent workloads
    When the reverse dependency endpoint is queried
    Then all active dependent workloads must be returned

  Scenario: Query dependency health
    Given normalized signals exist
    When health is queried
    Then current status, reasons and freshness must be returned

  Scenario: Query blast radius
    Given a resource has direct and transitive dependents
    When blast radius is queried
    Then direct and transitive workloads must be distinguished

  Scenario: Reject unauthorized tenant access
    Given a caller is not authorized for a tenant
    When the API is queried
    Then access must be denied
    And no tenant data must be disclosed
```

---

# 44. Suggested API endpoints

```text
GET /v1/clusters
GET /v1/clusters/{clusterId}
GET /v1/clusters/{clusterId}/dependencies

GET /v1/workloads
GET /v1/workloads/{workloadId}
GET /v1/workloads/{workloadId}/dependencies
GET /v1/workloads/{workloadId}/signals

GET /v1/resources
GET /v1/resources/{resourceId}
GET /v1/resources/{resourceId}/workloads
GET /v1/resources/{resourceId}/signals
GET /v1/resources/{resourceId}/limits
GET /v1/resources/{resourceId}/blast-radius

GET /v1/endpoints
GET /v1/endpoints/{endpointId}

GET /v1/providers
GET /v1/providers/{providerId}

GET /v1/health
GET /metrics
```

---

# 45. Feature — Multi-tenancy

```gherkin
Feature: Tenant isolation

  As a platform operator
  I want strict tenant isolation
  So that dependency data cannot leak

  Scenario: Isolate resources by tenant
    Given two tenants have resources with identical names
    When resources are stored
    Then their identifiers must remain distinct

  Scenario: Isolate workload queries
    Given a caller belongs to tenant A
    When workloads are queried
    Then only tenant A workloads must be returned

  Scenario: Isolate graph traversal
    Given a blast radius query is executed
    Then traversal must remain within the authorized tenant

  Scenario: Isolate exported metrics
    Given metrics from multiple tenants are exported
    Then a stable tenant identifier must be present
    And sensitive tenant names must not be required

  Scenario: Reject cross-tenant relationships
    Given a relationship references entities from different tenants
    When validation runs
    Then the relationship must be rejected
```

---

# 46. Feature — Azure authentication and authorization

```gherkin
Feature: Azure access security

  As a security owner
  I want read-only cloud access
  So that the observer cannot modify infrastructure

  Scenario: Authenticate with Workload Identity
    Given the observer runs in Kubernetes
    And Workload Identity is configured
    When an Azure token is requested
    Then no client secret must be required

  Scenario: Operate with read-only permissions
    Given the observer has Azure permissions
    When discovery and metric collection run
    Then no Azure write operation may be performed

  Scenario: Handle insufficient permissions
    Given one resource cannot be read
    When discovery runs
    Then the access failure must be recorded
    And other resources must continue to be processed

  Scenario: Distinguish inaccessible from deleted
    Given a previously known resource becomes inaccessible
    When discovery runs
    Then the resource must not be marked deleted solely because of authorization failure
```

---

# 47. Feature — Resilience

```gherkin
Feature: Service resilience

  As a platform operator
  I want failures isolated
  So that one provider failure does not stop the service

  Scenario: Kubernetes API unavailable
    Given the Kubernetes API is unavailable
    When discovery runs
    Then existing workload data must remain available
    And provider collection for known dependencies may continue

  Scenario: Azure Resource Graph unavailable
    Given Azure Resource Graph is unavailable
    When inventory runs
    Then the last successful inventory must remain active
    And runtime processing must continue

  Scenario: Metrics provider unavailable
    Given Azure Monitor or a provider API is unavailable
    When collection runs
    Then other providers must continue
    And stale data age must increase

  Scenario: Event bus unavailable
    Given the event bus is unavailable
    When events are published
    Then events must be buffered within bounded limits
    And publication must be retried

  Scenario: Metrics backend unavailable
    Given the metrics backend is unavailable
    When export runs
    Then bounded buffering must be used
    And dropped samples must be counted

  Scenario: Restart without data loss
    Given dependency state is persisted
    When the service restarts
    Then known entities and relationships must be restored
```

---

# 48. Feature — Internal observability

```gherkin
Feature: Observer self-monitoring

  As a platform operator
  I want the observer itself monitored
  So that missing telemetry is detectable

  Scenario: Expose discovery metrics
    When internal metrics are scraped
    Then the following must be available:
      | metric                                    |
      | omnivya_clusters_discovered              |
      | omnivya_workloads_discovered             |
      | omnivya_resources_discovered             |
      | omnivya_endpoints_discovered             |
      | omnivya_dependencies_active              |
      | omnivya_dependencies_candidate           |
      | omnivya_dependencies_unresolved          |
      | omnivya_discovery_cycle_duration_seconds |
      | omnivya_discovery_errors_total           |

  Scenario: Expose collection metrics
    When internal metrics are scraped
    Then the following must be available:
      | metric                                  |
      | omnivya_metric_requests_total          |
      | omnivya_metric_request_errors_total    |
      | omnivya_metric_throttled_total         |
      | omnivya_metric_series_exported_total   |
      | omnivya_metric_series_dropped_total    |
      | omnivya_collection_lag_seconds         |

  Scenario: Expose graph metrics
    When internal metrics are scraped
    Then graph reconciliation duration must be available
    And unresolved endpoint count must be available
    And relationship confidence distributions must be available

  Scenario: Expose provider adapter metrics
    When internal metrics are scraped
    Then adapter requests, failures and durations must be available
```

---

# 49. Feature — Global configuration

```gherkin
Feature: Global configuration

  As a platform operator
  I want global configuration
  So that resources do not require individual configuration

  Scenario: Configure discovery intervals
    Given global discovery intervals are configured
    When the service starts
    Then Kubernetes, cloud and metric discovery must use their respective intervals

  Scenario: Configure confidence thresholds
    Given confidence thresholds are configured
    When dependency classification runs
    Then the configured thresholds must be applied

  Scenario: Configure supported resource types
    Given a resource-type allowlist is configured
    When inventory runs
    Then supported types must be processed

  Scenario: Configure cardinality budgets
    Given global and per-resource series budgets are configured
    When series are generated
    Then the budgets must be enforced

  Scenario: Configure evidence expiration
    Given evidence retention windows are configured
    When reconciliation runs
    Then stale evidence must expire according to policy

  Scenario: Onboard a new resource automatically
    Given a new supported resource is used by a workload
    When discovery runs
    Then the dependency must be discovered
    And no resource-specific configuration must be required
```

---

# 50. Suggested configuration structure

```yaml
server:
  httpAddress: ":8080"
  metricsAddress: ":9090"

discovery:
  kubernetesInterval: 2m
  cloudInventoryInterval: 10m
  metricDefinitionInterval: 6h
  privateEndpointInterval: 10m
  identityInterval: 15m

runtime:
  dnsEvidenceTTL: 1h
  networkEvidenceTTL: 30m
  dependencyInactiveAfter: 24h

confidence:
  confirmedThreshold: 0.80
  activeThreshold: 0.50
  candidateThreshold: 0.20

collection:
  interval: 1m
  lookback: 5m
  batchSize: 50
  maxRetries: 5

cardinality:
  maxSeriesPerResource: 5000
  maxSeriesGlobal: 500000
  maxDimensionValues: 100

providers:
  azure:
    enabled: true
  external:
    enabled: true

export:
  prometheus:
    enabled: true
  otlp:
    enabled: false
  events:
    enabled: true
```

---

# 51. Minimal data model

## 51.1 Tenant

```go
type Tenant struct {
    ID        string
    Name      string
    Active    bool
    CreatedAt time.Time
    UpdatedAt time.Time
}
```

## 51.2 Cluster

```go
type Cluster struct {
    ID          string
    TenantID    string
    Provider    string
    ProviderID  string
    Name        string
    Region      string
    Version     string
    Active      bool
    FirstSeenAt time.Time
    LastSeenAt  time.Time
}
```

## 51.3 Workload

```go
type Workload struct {
    ID          string
    TenantID    string
    ClusterID   string
    Namespace   string
    Name        string
    Kind        string
    Criticality string
    Active      bool
    FirstSeenAt time.Time
    LastSeenAt  time.Time
}
```

## 51.4 Endpoint

```go
type Endpoint struct {
    ID          string
    TenantID    string
    Hostname    string
    IPAddress   string
    Port        int
    Protocol    string
    Provider    string
    Type        string
    Active      bool
    FirstSeenAt time.Time
    LastSeenAt  time.Time
}
```

## 51.5 Resource

```go
type Resource struct {
    ID             string
    TenantID       string
    Provider       string
    ProviderID     string
    Type           string
    Name           string
    SubscriptionID string
    ResourceGroup  string
    Region         string
    SKU            map[string]string
    Metadata       map[string]string
    Active         bool
    FirstSeenAt    time.Time
    LastSeenAt     time.Time
}
```

## 51.6 Dependency

```go
type Dependency struct {
    ID           string
    TenantID     string
    SourceID     string
    TargetID     string
    SourceType   string
    TargetType   string
    Status       string
    Confidence   float64
    Criticality  string
    FirstSeenAt  time.Time
    LastSeenAt   time.Time
    RejectedAt   *time.Time
}
```

## 51.7 Capacity limit

```go
type CapacityLimit struct {
    ID             string
    TenantID       string
    ResourceID     string
    Name           string
    Value          float64
    Unit           string
    Kind           string
    Source         string
    EffectiveAt    time.Time
    LastVerifiedAt time.Time
    Confidence     float64
}
```

## 51.8 Metric definition

```go
type MetricDefinition struct {
    ID                   string
    ResourceType         string
    ProviderMetricName   string
    NormalizedSignal     string
    Unit                 string
    Aggregations         []string
    Dimensions           []string
    HighCardinality      bool
    CollectionPriority   int
}
```

## 51.9 Normalized signal

```go
type NormalizedSignal struct {
    ID            string
    TenantID      string
    ResourceID    string
    WorkloadID    string
    Signal        string
    Value         float64
    Unit          string
    Status        string
    SourceMetric  string
    SourceTime    time.Time
    ProcessedTime time.Time
}
```

---

# 52. Persistence requirements

The service must persist:

* current inventory;
* historical inventory changes;
* workloads;
* endpoints;
* dependency relationships;
* evidence;
* capacity limits;
* provider quotas;
* normalized health state;
* manual overrides;
* reconciliation state;
* event delivery state.

The service does not need to persist every raw metric sample if an external metrics backend is configured.

---

# 53. Consistency requirements

The system must guarantee:

* idempotent discovery;
* deterministic resource identifiers;
* deterministic relationship identifiers;
* no duplicate active relationships;
* monotonic first-seen timestamps;
* updateable last-seen timestamps;
* tenant-bound graph edges;
* event deduplication;
* safe replay of provider events.

---

# 54. Security requirements

The service must:

* use read-only cloud permissions;
* support Workload Identity;
* avoid static cloud secrets;
* redact credentials;
* encrypt persistent data at rest;
* encrypt network communications;
* isolate tenants;
* validate all provider responses;
* enforce API authorization;
* log administrative actions;
* prevent cross-tenant graph traversal;
* avoid storing secret values;
* support credential rotation for provider adapters.

---

# 55. Non-functional requirements

## 55.1 Scalability

The service should support at minimum:

```text
100 clusters
10,000 workloads
100,000 pods
50,000 external endpoints
20,000 cloud resources
500,000 active dependency relationships
5,000,000 metric series after normalization
```

## 55.2 Performance

Targets:

```text
Workload query p95             < 300 ms
Resource query p95             < 300 ms
Blast-radius query p95         < 2 s
Dependency reconciliation      < 5 min
Metric normalization delay     < 2 min
```

## 55.3 Availability

Targets:

```text
Query API availability         >= 99.9%
Discovery pipeline availability >= 99.5%
Event publication availability >= 99.9%
```

---

# 56. Service-level objectives

```gherkin
Feature: Observer service-level objectives

  Scenario: Runtime dependency freshness
    Given a new runtime dependency appears
    When the observer operates normally
    Then the dependency should be visible within five minutes

  Scenario: Cloud inventory freshness
    Given a cloud resource changes
    When the observer operates normally
    Then the change should be visible within fifteen minutes

  Scenario: Metric freshness
    Given the provider exposes a new metric sample
    When the observer operates normally
    Then the normalized signal should be available within five minutes

  Scenario: Health event delivery
    Given a critical dependency health change occurs
    When the observer operates normally
    Then the health event should be published within one minute

  Scenario: Query API availability
    Given the service is in production
    Then API availability must meet the configured SLO
```

---

# 57. Initial implementation components

The initial implementation should be decomposed into:

```text
kubernetes-discovery
cloud-inventory
identity-resolver
dns-correlator
runtime-flow-correlator
private-endpoint-resolver
dependency-engine
metric-definition-discovery
metric-collector
capacity-engine
quota-engine
signal-normalizer
health-engine
graph-query-api
prometheus-exporter
otlp-exporter
event-publisher
provider-adapter-runtime
```

---

# 58. Initial resource profiles

The first version should include dedicated profiles for:

```text
Azure Storage
Azure Load Balancer
Azure Key Vault
Azure PostgreSQL
Azure SQL
Azure Cache
Azure Service Bus
Azure Event Hubs
Azure Cosmos DB
Azure NAT Gateway
Azure Application Gateway
Generic HTTPS Provider
Generic TCP Provider
```

Each profile should define:

```text
supported raw metrics
preferred aggregation
approved dimensions
RED mapping
USE mapping
Golden Signal mapping
capacity limits
quota sources
health thresholds
cardinality rules
```

---

# 59. Out of scope for the initial version

The following are excluded:

* automatic cloud resource modification;
* automatic quota increase;
* automatic scaling;
* automatic remediation;
* TLS decryption;
* secret value inspection;
* full log collection;
* replacement of Azure Monitor;
* replacement of OpenTelemetry;
* exhaustive support for every Azure resource type;
* exhaustive support for every SaaS provider;
* AI-generated capacity limits;
* AI-generated dependency relationships without evidence;
* automatic business SLO creation;
* automatic incident resolution.

---

# 60. Initial delivery criteria

The first production-capable version is complete when it can:

1. discover Kubernetes workloads;
2. observe outbound DNS queries;
3. observe outbound network flows;
4. correlate Pods to owning workloads;
5. resolve private IPs to Azure Private Endpoints;
6. resolve Private Endpoints to Azure resources;
7. correlate Workload Identity with Managed Identity;
8. discover Azure RBAC authorization candidates;
9. distinguish candidate and active dependencies;
10. inventory supported Azure resources;
11. discover Azure metric definitions dynamically;
12. collect metrics using batch APIs where possible;
13. identify resource SKUs;
14. enrich resources with known capacity limits;
15. retrieve provider quotas where supported;
16. normalize RED signals;
17. normalize USE signals;
18. generate Golden Signals;
19. expose normalized Prometheus metrics;
20. optionally export OTLP metrics;
21. publish dependency and health events;
22. expose workload-to-resource queries;
23. expose resource-to-workload queries;
24. calculate direct blast radius;
25. calculate transitive blast radius;
26. enforce tenant isolation;
27. enforce cardinality budgets;
28. operate without per-resource configuration;
29. continue operating during partial provider failures;
30. never persist secret values.
