@phase-3
Feature: Cluster infrastructure discovery
  As a platform observer
  I want to discover infrastructure directly supporting a Kubernetes cluster
  So that cluster-level dependencies are visible

  Scenario: Discover the cluster Load Balancer
    Given a Kubernetes cluster uses an Azure Load Balancer
    When cluster topology discovery runs
    Then the Load Balancer must be associated with the cluster

  Scenario: Discover public IP resources
    Given a cluster Load Balancer uses public IP resources
    When topology discovery runs
    Then the public IP resources must be associated with the Load Balancer

  Scenario: Discover cluster subnets
    Given cluster nodes use one or more Azure subnets
    When topology discovery runs
    Then the subnets must be associated with the cluster

  Scenario: Discover NAT Gateway
    Given a cluster subnet uses a NAT Gateway
    When topology discovery runs
    Then the NAT Gateway must be associated with the subnet
    And with the cluster egress path

  Scenario: Discover Application Gateway
    Given ingress traffic uses an Application Gateway
    When topology discovery runs
    Then the Application Gateway must be represented
    And its relationship with the cluster ingress path must be recorded
