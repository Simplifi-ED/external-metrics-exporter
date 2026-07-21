@phase-0 @privacy
Feature: Secret protection
  As a security owner
  I want the observer to avoid collecting secret values
  So that monitoring cannot expose credentials

  Scenario: Do not read Kubernetes Secret values
    Given a workload references a Kubernetes Secret
    When the workload is analyzed
    Then the Secret name may be recorded
    And the referenced key names may be recorded
    But Secret values must not be read

  Scenario: Do not persist connection strings
    Given an endpoint is discovered from a connection string
    When the endpoint is extracted
    Then only the hostname, port and protocol may be retained
    And credentials must be discarded immediately

  Scenario: Redact sensitive log fields
    Given a provider API returns a sensitive token
    When an error is logged
    Then the token must not appear in the log

  Scenario: Reject unsafe debug mode
    Given debug logging is enabled
    When sensitive input is processed
    Then sensitive values must still be redacted
