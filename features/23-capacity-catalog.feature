@phase-5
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
      | field             |
      | limit name        |
      | value             |
      | unit              |
      | source            |
      | effective date    |
      | verification date |
      | confidence        |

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
