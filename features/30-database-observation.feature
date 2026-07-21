@phase-6
Feature: Database resource observation
  As a service owner
  I want database dependencies monitored
  So that application health includes database capacity and performance

  Scenario: Monitor active connections
    Given active connection metrics are available
    And the connection limit is known
    When USE normalization runs
    Then connection utilization must be calculated

  Scenario: Monitor CPU utilization
    Given CPU metrics are available
    When USE normalization runs
    Then CPU utilization must be exposed

  Scenario: Monitor storage saturation
    Given used storage and provisioned storage are available
    When USE normalization runs
    Then storage saturation must be calculated

  Scenario: Monitor failed connections
    Given failed connection metrics are available
    When RED normalization runs
    Then failed connections must contribute to the error signal

  Scenario: Monitor query latency when available
    Given a supported database exposes latency metrics
    When RED normalization runs
    Then duration must be generated
