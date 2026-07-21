@phase-7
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
