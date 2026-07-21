@phase-3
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
      | source            | relationship                      | target            |
      | workload          | WORKLOAD_CALLS_ENDPOINT           | endpoint          |
      | endpoint          | ENDPOINT_RESOLVES_TO_IP           | private-ip        |
      | private-ip        | IP_BELONGS_TO_NETWORK_INTERFACE   | network-interface |
      | network-interface | BELONGS_TO_PRIVATE_ENDPOINT       | private-endpoint  |
      | private-endpoint  | PRIVATE_ENDPOINT_TARGETS_RESOURCE | cloud-resource    |

  Scenario: Handle unresolved private IP
    Given a private IP cannot be mapped to an Azure resource
    When resolution runs
    Then the endpoint must remain registered
    And the resource type must remain unresolved
    And no resource association must be fabricated
