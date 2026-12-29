package sks_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"

	egoscale "github.com/exoscale/egoscale/v3"
	"github.com/exoscale/terraform-provider-exoscale/pkg/testutils"
	"github.com/exoscale/terraform-provider-exoscale/pkg/utils"
)

const (
	sksNodepoolAddonStorageLVM = "storage-lvm"
)

func TestAccResourceSKSNodepool(t *testing.T) {
	t.Parallel()

	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
		return
	}

	var (
		r           = "exoscale_sks_nodepool.test"
		sksCluster  egoscale.SKSCluster
		sksNodepool egoscale.SKSNodepool
	)

	td := sksTestdata{Zone: testutils.TestZone(), ID: time.Now().UnixNano()}
	name := testutils.ResourceName(td.ID)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.AccPreCheck(t) },
		ProtoV6ProviderFactories: testutils.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckResourceSKSNodepoolDestroy(r),
		Steps: []resource.TestStep{
			{
				// Create
				Config: parseSKSConfig(t, "./testdata/011.sksnp_create.tf.tmpl", td),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckResourceSKSClusterExists("exoscale_sks_cluster.test", &sksCluster),
					testAccCheckResourceSKSNodepoolExists(r, &sksNodepool),
					func(s *terraform.State) error {
						a := assert.New(t)

						a.Equal("description-test", sksNodepool.Description)
						a.Equal(int64(100), sksNodepool.DiskSize)
						a.Equal("acctest", sksNodepool.Labels["test"])
						a.Equal(name, sksNodepool.Name)
						a.Equal("test", sksNodepool.InstancePrefix)
						a.Equal(int64(2), sksNodepool.Size)
						a.True(slices.Contains(sksNodepool.Addons, sksNodepoolAddonStorageLVM))
						a.Equal(egoscale.SKSNodepoolTaint{Value: "test", Effect: "NoSchedule"}, sksNodepool.Taints["test"])
						if a.NotNil(sksNodepool.CPUManager) {
							a.Equal(egoscale.CPUManagerPolicyNone, sksNodepool.CPUManager.Policy)
							a.Empty(sksNodepool.CPUManager.PolicyOptions)
							a.Equal("10s", sksNodepool.CPUManager.ReconcilePeriod)
						}
						if a.NotNil(sksNodepool.KubeletImageGC) {
							a.Equal("1m", sksNodepool.KubeletImageGC.MinAge)
							a.Equal(int64(13), sksNodepool.KubeletImageGC.HighThreshold)
							a.Equal(int64(12), sksNodepool.KubeletImageGC.LowThreshold)
						}
						if a.NotNil(sksNodepool.KubeReserved) {
							a.Equal("200m", sksNodepool.KubeReserved.CPU)
							a.Equal("512Mi", sksNodepool.KubeReserved.Memory)
							a.Equal("1Gi", sksNodepool.KubeReserved.EphemeralStorage)
						}
						if a.NotNil(sksNodepool.KubeletMaxPods) {
							a.Equal(int64(210), *sksNodepool.KubeletMaxPods)
						}
						if a.NotNil(sksNodepool.SystemReserved) {
							a.Equal("100m", sksNodepool.SystemReserved.CPU)
							a.Equal("2Gi", sksNodepool.SystemReserved.EphemeralStorage)
						}
						return nil
					},
					resource.TestCheckResourceAttrSet(r, "created_at"),
					resource.TestCheckResourceAttr(r, "cpu_manager.policy", "none"),
					resource.TestCheckResourceAttr(r, "cpu_manager.reconcile_period", "10s"),
					resource.TestCheckResourceAttr(r, "description", "description-test"),
					resource.TestCheckResourceAttr(r, "disk_size", "100"),
					resource.TestMatchResourceAttr(r, "instance_pool_id", testUUIDRegex),
					resource.TestCheckResourceAttr(r, "instance_prefix", "test"),
					resource.TestCheckResourceAttr(r, "instance_type", "standard.small"),
					resource.TestCheckResourceAttr(r, "ipv6", "false"),
					resource.TestCheckResourceAttr(r, "kubelet_image_gc.min_age", "1m"),
					resource.TestCheckResourceAttr(r, "kubelet_image_gc.high_threshold", "13"),
					resource.TestCheckResourceAttr(r, "kubelet_image_gc.low_threshold", "12"),
					resource.TestCheckResourceAttr(r, "kubelet_max_pods", "210"),
					resource.TestCheckResourceAttr(r, "kube_reserved.cpu", "200m"),
					resource.TestCheckResourceAttr(r, "kube_reserved.memory", "512Mi"),
					resource.TestCheckResourceAttr(r, "kube_reserved.ephemeral_storage", "1Gi"),
					resource.TestCheckResourceAttr(r, "labels.test", "acctest"),
					resource.TestCheckResourceAttr(r, "name", name),
					resource.TestCheckResourceAttr(r, "nvidia_dra_driver", "false"),
					resource.TestCheckResourceAttr(r, "size", "2"),
					resource.TestCheckResourceAttrSet(r, "state"),
					resource.TestCheckResourceAttr(r, "storage_lvm", "true"),
					resource.TestCheckResourceAttr(r, "system_reserved.cpu", "100m"),
					resource.TestCheckResourceAttr(r, "system_reserved.ephemeral_storage", "2Gi"),
					resource.TestCheckResourceAttr(r, "taints.test", "test:NoSchedule"),
					resource.TestMatchResourceAttr(r, "template_id", testUUIDRegex),
					resource.TestCheckResourceAttrSet(r, "version"),
				),
			},
			{
				// Update
				Config: parseSKSConfig(t, "./testdata/012.sksnp_update.tf.tmpl", td),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckResourceSKSNodepoolExists(r, &sksNodepool),
					func(s *terraform.State) error {
						a := assert.New(t)

						a.Len(sksNodepool.AntiAffinityGroups, 1)
						a.Equal("description-test-updated", sksNodepool.Description)
						a.Equal(int64(110), sksNodepool.DiskSize)
						a.Equal("acctest-updated", sksNodepool.Labels["test"])
						a.Equal(name+"-updated", sksNodepool.Name)
						a.Equal("pool", sksNodepool.InstancePrefix)
						a.Len(sksNodepool.PrivateNetworks, 1)
						a.Len(sksNodepool.SecurityGroups, 1)
						a.Equal(int64(1), sksNodepool.Size)
						a.Equal(egoscale.SKSNodepoolTaint{Value: "test-updated", Effect: "NoSchedule"}, sksNodepool.Taints["test"])
						a.Equal(egoscale.SKSNodepoolPublicIPAssignmentDual, sksNodepool.PublicIPAssignment)
						if a.NotNil(sksNodepool.CPUManager) {
							a.Equal(egoscale.CPUManagerPolicyStatic, sksNodepool.CPUManager.Policy)
							a.Equal([]string{"distribute-cpus-across-numa"}, sksNodepool.CPUManager.PolicyOptions)
							a.Equal("30s", sksNodepool.CPUManager.ReconcilePeriod)
						}
						if a.NotNil(sksNodepool.KubeReserved) {
							a.Equal("300m", sksNodepool.KubeReserved.CPU)
						}
						if a.NotNil(sksNodepool.SystemReserved) {
							a.Equal("200m", sksNodepool.SystemReserved.CPU)
							a.Equal("4Gi", sksNodepool.SystemReserved.EphemeralStorage)
						}
						return nil
					},
					resource.TestCheckResourceAttr(r, "anti_affinity_group_ids.#", "1"),
					resource.TestMatchResourceAttr(r, "cluster_id", testUUIDRegex),
					resource.TestCheckResourceAttrSet(r, "created_at"),
					resource.TestCheckResourceAttr(r, "cpu_manager.policy", "static"),
					resource.TestCheckResourceAttr(r, "cpu_manager.policy_options.#", "1"),
					resource.TestCheckTypeSetElemAttr(r, "cpu_manager.policy_options.*", "distribute-cpus-across-numa"),
					resource.TestCheckResourceAttr(r, "cpu_manager.reconcile_period", "30s"),
					resource.TestCheckResourceAttr(r, "description", "description-test-updated"),
					resource.TestCheckResourceAttr(r, "disk_size", "110"),
					resource.TestMatchResourceAttr(r, "instance_pool_id", testUUIDRegex),
					resource.TestCheckResourceAttr(r, "instance_prefix", "pool"),
					resource.TestCheckResourceAttr(r, "instance_type", "standard.medium"),
					resource.TestCheckResourceAttr(r, "ipv6", "true"),
					resource.TestCheckResourceAttr(r, "kube_reserved.cpu", "300m"),
					resource.TestCheckResourceAttr(r, "labels.test", "acctest-updated"),
					resource.TestCheckResourceAttr(r, "name", name+"-updated"),
					resource.TestCheckResourceAttr(r, "private_network_ids.#", "1"),
					resource.TestCheckResourceAttr(r, "security_group_ids.#", "1"),
					resource.TestCheckResourceAttr(r, "size", "1"),
					resource.TestCheckResourceAttrSet(r, "state"),
					resource.TestCheckResourceAttr(r, "system_reserved.cpu", "200m"),
					resource.TestCheckResourceAttr(r, "system_reserved.ephemeral_storage", "4Gi"),
					resource.TestCheckResourceAttr(r, "taints.test", "test-updated:NoSchedule"),
					resource.TestMatchResourceAttr(r, "template_id", testUUIDRegex),
					resource.TestCheckResourceAttrSet(r, "version"),
				),
			},
			{
				// Import
				ResourceName: r,
				ImportStateIdFunc: func(sksCluster *egoscale.SKSCluster, sksNodepool *egoscale.SKSNodepool) resource.ImportStateIdFunc {
					return func(*terraform.State) (string, error) {
						return fmt.Sprintf("%s/%s@%s", sksCluster.ID, sksNodepool.ID, testutils.TestZone()), nil
					}
				}(&sksCluster, &sksNodepool),
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Remove the memory and ephemeral_storage subfields from the
				// kube_reserved block: the provider must not reuse their
				// previous values from the state in the update payload, so
				// the API clears the reservations.
				Config: parseSKSConfig(t, "./testdata/027.sksnp_update_kube_reserved.tf.tmpl", td),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckResourceSKSNodepoolExists(r, &sksNodepool),
					func(s *terraform.State) error {
						a := assert.New(t)

						if a.NotNil(sksNodepool.KubeReserved) {
							a.Equal("300m", sksNodepool.KubeReserved.CPU)
							a.Equal("", sksNodepool.KubeReserved.Memory)
							a.Equal("", sksNodepool.KubeReserved.EphemeralStorage)
						}
						return nil
					},
					resource.TestCheckResourceAttr(r, "cpu_manager.policy", "static"),
					resource.TestCheckResourceAttr(r, "cpu_manager.policy_options.#", "1"),
					resource.TestCheckResourceAttr(r, "kube_reserved.cpu", "300m"),
					resource.TestCheckNoResourceAttr(r, "kube_reserved.memory"),
					resource.TestCheckNoResourceAttr(r, "kube_reserved.ephemeral_storage"),
					resource.TestCheckResourceAttr(r, "system_reserved.cpu", "200m"),
				),
			},
			{
				// Switch the cpu_manager policy from "static" to "none" and
				// remove the policy_options and reconcile_period subfields:
				// the provider must send the block as configured, without
				// the subfields that were part of the state, so the API
				// drops them.
				Config: parseSKSConfig(t, "./testdata/028.sksnp_update_cpu_manager.tf.tmpl", td),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckResourceSKSNodepoolExists(r, &sksNodepool),
					func(s *terraform.State) error {
						a := assert.New(t)

						if a.NotNil(sksNodepool.CPUManager) {
							a.Equal(egoscale.CPUManagerPolicyNone, sksNodepool.CPUManager.Policy)
							a.Empty(sksNodepool.CPUManager.PolicyOptions)
							a.Equal("", sksNodepool.CPUManager.ReconcilePeriod)
						}
						if a.NotNil(sksNodepool.KubeReserved) {
							a.Equal("300m", sksNodepool.KubeReserved.CPU)
						}
						return nil
					},
					resource.TestCheckResourceAttr(r, "cpu_manager.policy", "none"),
					resource.TestCheckNoResourceAttr(r, "cpu_manager.policy_options.#"),
					resource.TestCheckNoResourceAttr(r, "cpu_manager.reconcile_period"),
					resource.TestCheckResourceAttr(r, "kube_reserved.cpu", "300m"),
				),
			},
			{
				// Update kubelet image GC, and remove the cpu_manager,
				// kube_reserved and system_reserved blocks: the provider must
				// send them as empty objects so the API clears them.
				Config: parseSKSConfig(t, "./testdata/013.sksnp_update_kubelet_gc.tf.tmpl", td),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckResourceSKSNodepoolExists(r, &sksNodepool),
					func(s *terraform.State) error {
						a := assert.New(t)

						if a.NotNil(sksNodepool.KubeletImageGC) {
							a.Equal("5m", sksNodepool.KubeletImageGC.MinAge)
							a.Equal(int64(85), sksNodepool.KubeletImageGC.HighThreshold)
							a.Equal(int64(75), sksNodepool.KubeletImageGC.LowThreshold)
						}
						a.Nil(sksNodepool.CPUManager)
						a.Nil(sksNodepool.KubeReserved)
						a.Nil(sksNodepool.SystemReserved)
						return nil
					},
					resource.TestCheckResourceAttr(r, "kubelet_image_gc.min_age", "5m"),
					resource.TestCheckResourceAttr(r, "kubelet_image_gc.high_threshold", "85"),
					resource.TestCheckResourceAttr(r, "kubelet_image_gc.low_threshold", "75"),
					resource.TestCheckNoResourceAttr(r, "cpu_manager.policy"),
					resource.TestCheckNoResourceAttr(r, "kube_reserved.cpu"),
					resource.TestCheckNoResourceAttr(r, "system_reserved.cpu"),
				),
			},
			{
				// Attach to a VPC. The cpu_manager, kube_reserved and
				// system_reserved blocks were removed in the previous step:
				// this update leaves them null (a no-op for the API), and
				// they must stay cleared.
				Config: parseSKSConfig(t, "./testdata/025.sksnp_update_vpc.tf.tmpl", td),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckResourceSKSNodepoolExists(r, &sksNodepool),
					func(s *terraform.State) error {
						a := assert.New(t)

						if a.NotNil(sksNodepool.IPForwarding) {
							a.True(*sksNodepool.IPForwarding)
						}
						if a.NotNil(sksNodepool.Vpc) {
							a.Len(sksNodepool.Vpc.Subnets, 1)
						}
						a.Nil(sksNodepool.CPUManager)
						a.Nil(sksNodepool.KubeReserved)
						a.Nil(sksNodepool.SystemReserved)
						return nil
					},
					resource.TestCheckResourceAttr(r, "ip_forwarding", "true"),
					resource.TestCheckResourceAttrPair(r, "vpc.id", "exoscale_vpc.test", "id"),
					resource.TestCheckResourceAttr(r, "vpc.subnet_ids.#", "1"),
					resource.TestCheckResourceAttrPair(r, "vpc.subnet_ids.0", "exoscale_vpc_subnet.test", "id"),
				),
			},
			{
				// Detach from the VPC
				Config: parseSKSConfig(t, "./testdata/026.sksnp_update_vpc_detach.tf.tmpl", td),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckResourceSKSNodepoolExists(r, &sksNodepool),
					func(s *terraform.State) error {
						a := assert.New(t)

						a.Nil(sksNodepool.Vpc)
						return nil
					},
					resource.TestCheckResourceAttr(r, "ip_forwarding", "false"),
					resource.TestCheckNoResourceAttr(r, "vpc"),
				),
			},
		},
	})
}

func testAccCheckResourceSKSNodepoolExists(r string, sksNodepool *egoscale.SKSNodepool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[r]
		if !ok {
			return errors.New("resource not found in the state")
		}

		if rs.Primary.ID == "" {
			return errors.New("resource ID not set")
		}

		clusterID, ok := rs.Primary.Attributes["cluster_id"]
		if !ok {
			return errors.New(`resource attribute "cluster_id" not set`)
		}

		defaultClient, err := testutils.APIClientV3()
		if err != nil {
			return fmt.Errorf("unable to initialize Exoscale client: %s", err)
		}
		ctx := context.Background()
		client, err := utils.SwitchClientZone(
			ctx,
			defaultClient,
			egoscale.ZoneName(testutils.TestZone()),
		)
		if err != nil {
			return fmt.Errorf("unable to initialize Exoscale client: %s", err)
		}

		cluster, err := client.GetSKSCluster(ctx, egoscale.UUID(clusterID))
		if err != nil {
			return err
		}

		for i := range cluster.Nodepools {
			if cluster.Nodepools[i].ID.String() == rs.Primary.ID {
				*sksNodepool = cluster.Nodepools[i]
				return nil
			}
		}

		return fmt.Errorf("resource SKS Nodepool %q not found", rs.Primary.ID)
	}
}

func testAccCheckResourceSKSNodepoolDestroy(r string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[r]
		if !ok {
			return errors.New("resource not found in the state")
		}

		if rs.Primary.ID == "" {
			return errors.New("resource ID not set")
		}

		clusterID, ok := rs.Primary.Attributes["cluster_id"]
		if !ok {
			return errors.New(`resource attribute "cluster_id" not set`)
		}

		defaultClient, err := testutils.APIClientV3()
		if err != nil {
			return fmt.Errorf("unable to initialize Exoscale client: %s", err)
		}
		ctx := context.Background()
		client, err := utils.SwitchClientZone(
			ctx,
			defaultClient,
			egoscale.ZoneName(testutils.TestZone()),
		)
		if err != nil {
			return fmt.Errorf("unable to initialize Exoscale client: %s", err)
		}

		cluster, err := client.GetSKSCluster(ctx, egoscale.UUID(clusterID))
		if err != nil {
			if errors.Is(err, egoscale.ErrNotFound) {
				return nil
			}
			return err
		}

		for i := range cluster.Nodepools {
			if cluster.Nodepools[i].ID.String() == rs.Primary.ID {
				return errors.New("SKS Nodepool still exists")
			}
		}

		return nil
	}
}
