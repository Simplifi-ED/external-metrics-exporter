@phase-7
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
