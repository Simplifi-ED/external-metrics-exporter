@phase-6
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
