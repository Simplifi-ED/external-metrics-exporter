@phase-7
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
