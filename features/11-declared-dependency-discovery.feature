@phase-1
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
