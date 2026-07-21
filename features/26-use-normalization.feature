@phase-6
Feature: USE signal normalization
  As a platform operator
  I want capacity signals normalized into USE
  So that saturation can be evaluated consistently

  Scenario: Calculate utilization
    Given observed usage is 700
    And the effective limit is 1000
    When USE normalization runs
    Then utilization must equal 0.70

  Scenario: Calculate remaining capacity
    Given utilization is 0.70
    When capacity evaluation runs
    Then remaining capacity must equal 0.30

  Scenario: Calculate storage saturation
    Given used storage is 800 gigabytes
    And provisioned storage is 1000 gigabytes
    When USE normalization runs
    Then saturation must equal 0.80

  Scenario: Detect throttling as saturation
    Given the provider reports throttling
    When USE normalization runs
    Then saturation must be considered present
    And the reason must include "provider-throttling"

  Scenario: Avoid division by zero
    Given the effective limit is zero or unknown
    When USE normalization runs
    Then no ratio must be generated
    And the signal status must be "limit-unknown"
