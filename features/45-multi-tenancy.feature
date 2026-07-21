@phase-4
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
