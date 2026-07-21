@delivery
Feature: Initial delivery criteria
  As a platform operator
  I want a production-capable External Dependency Observer
  So that external infrastructure dependencies are discoverable, monitored and queryable without per-resource configuration

  Scenario: Discover Kubernetes workloads
    Given the observer is deployed with read-only Kubernetes access
    When discovery runs
    Then workloads must be discovered and persisted

  Scenario: Observe outbound DNS queries
    Given runtime DNS events are available
    When the DNS pipeline runs
    Then DNS-observed dependencies must be recorded

  Scenario: Observe outbound network flows
    Given runtime network flow events are available
    When the flow pipeline runs
    Then network-observed dependencies must be recorded

  Scenario: Correlate pods to owning workloads
    Given pods belong to controller-owned workloads
    When ownership resolution runs
    Then pods must be associated with their primary workload

  Scenario: Resolve private IPs to Azure Private Endpoints
    Given a workload connects to a private IP backed by a Private Endpoint
    When Azure network resolution runs
    Then the Private Endpoint must be identified

  Scenario: Resolve Private Endpoints to Azure resources
    Given a Private Endpoint targets an Azure resource
    When Private Endpoint resolution runs
    Then the target resource must be linked in the graph

  Scenario: Correlate Workload Identity with Managed Identity
    Given workloads use Azure Workload Identity
    When identity discovery runs
    Then managed identities must be associated with workloads

  Scenario: Discover Azure RBAC authorization candidates
    Given managed identities have role assignments
    When RBAC discovery runs
    Then authorization candidates must be recorded

  Scenario: Distinguish candidate and active dependencies
    Given dependencies have mixed evidence types
    When confidence evaluation runs
    Then candidate and active dependencies must be classified differently

  Scenario: Inventory supported Azure resources
    Given the observer has read-only Azure access
    When inventory runs
    Then supported Azure resources must be registered

  Scenario: Discover Azure metric definitions dynamically
    Given active Azure resources expose Azure Monitor metrics
    When metric definition discovery runs
    Then metric definitions must be discovered without per-resource configuration

  Scenario: Collect metrics using batch APIs where possible
    Given multiple active resources are compatible for batching
    When metric collection runs
    Then batch APIs must be used within configured limits

  Scenario: Identify resource SKUs
    Given Azure resources have SKU metadata
    When inventory runs
    Then SKUs must be recorded on resources

  Scenario: Enrich resources with known capacity limits
    Given a resource SKU is supported by the capacity catalog
    When capacity enrichment runs
    Then known limits must be attached

  Scenario: Retrieve provider quotas where supported
    Given a provider exposes quota APIs
    When quota collection runs
    Then quota usage and limits must be retrieved

  Scenario: Normalize RED signals
    Given raw provider metrics are available
    When RED normalization runs
    Then rate, errors and duration signals must be produced where supported

  Scenario: Normalize USE signals
    Given usage and limit data are available
    When USE normalization runs
    Then utilization and saturation signals must be produced where supported

  Scenario: Generate Golden Signals
    Given normalized signal inputs exist
    When Golden Signal generation runs
    Then traffic, errors, latency and saturation must be produced or marked unsupported

  Scenario: Expose normalized Prometheus metrics
    Given normalized signals exist
    When the Prometheus endpoint is scraped
    Then normalized dependency metrics must be exposed

  Scenario: Optionally export OTLP metrics
    Given OTLP export is enabled
    When signals are generated
    Then metrics may be exported through OTLP

  Scenario: Publish dependency and health events
    Given dependency or health state changes occur
    When reconciliation completes
    Then lifecycle events must be published

  Scenario: Expose workload-to-resource queries
    Given workloads have dependencies
    When workload dependency queries are executed
    Then workload-to-resource relationships must be returned

  Scenario: Expose resource-to-workload queries
    Given resources have dependent workloads
    When reverse dependency queries are executed
    Then resource-to-workload relationships must be returned

  Scenario: Calculate direct blast radius
    Given a resource has direct dependent workloads
    When blast radius is queried
    Then directly affected workloads must be returned

  Scenario: Calculate transitive blast radius
    Given transitive workload dependencies exist
    When blast radius is queried
    Then transitively affected workloads must be returned

  Scenario: Enforce tenant isolation
    Given multiple tenants are configured
    When data is stored and queried
    Then tenant boundaries must be enforced

  Scenario: Enforce cardinality budgets
    Given cardinality budgets are configured
    When metrics are exported
    Then series budgets must be enforced

  Scenario: Operate without per-resource configuration
    Given a new supported resource is used by a workload
    When discovery runs
    Then no resource-specific configuration must be required

  Scenario: Continue operating during partial provider failures
    Given one provider or scope fails
    When discovery or collection runs
    Then other providers and scopes must continue processing

  Scenario: Never persist secret values
    Given workloads reference secrets or connection strings
    When configuration is analyzed
    Then secret values must never be persisted
