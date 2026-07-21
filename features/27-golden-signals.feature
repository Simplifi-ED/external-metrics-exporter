@phase-6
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
