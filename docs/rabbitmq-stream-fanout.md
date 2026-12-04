# RabbitMQ Stream Fanout

> **Related docs**: [rabbitmq-upgrade-3.9-to-4.2.md](rabbitmq-upgrade-3.9-to-4.2.md)
> (mirrored-to-quorum queue migration) |
> [rabbitmq-per-pod-loadbalancer.md](rabbitmq-per-pod-loadbalancer.md)
> (client connectivity to individual nodes)

## Overview

OpenStack services use RabbitMQ **fanout exchanges** for notifications: every
subscriber receives every message published to the exchange. Two broker-side
implementations are available:

| Implementation | Broker objects | Consumer semantics |
|----------------|----------------|--------------------|
| Transient quorum queues | One quorum queue per subscriber per exchange | Queue keeps a per-subscriber backlog; ack/requeue |
| Stream fanout | One replicated append-only stream per exchange | Consumers read their own offset; no per-consumer queue |

This document records the evaluation of stream fanout and the work required to
enable it. It covers current behaviour, resilience, trade-offs, configuration,
and an implementation plan.

The motivation is queue count, not message throughput. At scale the number of
queues (each with metadata, a raft group, segment files, an Erlang process and
replicas) is the limiting factor; the OpenStack large-scale guide states that
throughput has never been the problem. Stream fanout collapses all subscribers
of an exchange onto a single log.

### Version context

- Streams require RabbitMQ 3.9+.
- RabbitMQ 4.x removes classic mirrored queues.
- RabbitMQ 4.3+ refuses to create non-durable, non-exclusive queues by
  default, so transient fanout/reply queues must be quorum queues
  (`rabbit_transient_quorum_queue=True`).
- Therefore the relevant comparison today is **transient quorum queues vs
  streams**, not classic queues vs streams.

## Current behaviour

### Fanout without streams

oslo.messaging creates a queue named `{topic}_fanout_{unique}` for each
subscriber. `unique` comes from the queue manager when `use_queue_manager` is
enabled, otherwise it is a random UUID.

- The queue is durable when `rabbit_transient_quorum_queue=True`.
- `rabbit_transient_queues_ttl` is applied as `x-expires`; `0` disables it.
- The queue is deleted when the consumer connection closes, unless a queue
  manager is in use.
- With a queue manager the queue name is stable across process restarts, so the
  queue and its backlog survive a service restart until the TTL expires.

### Fanout with streams

With `rabbit_stream_fanout=True`, oslo.messaging uses one queue named
`{topic}_fanout` per fanout exchange:

- The queue is declared durable with `x-queue-type: stream`.
- Consumers attach with `x-stream-offset: last`; the client advances the offset
  from message headers.
- `rabbit_transient_queues_ttl` changes meaning: it is applied as `x-max-age`
  (retention) rather than `x-expires`. `0` disables age-based retention.
- The queue is not deleted when a consumer disconnects, because all consumers
  share it.
- Enabling the option requires `rabbit_qos_prefetch_count > 0` and
  `rabbit_transient_quorum_queue=True`; otherwise oslo.messaging raises a
  `RuntimeError`.

### Relevant oslo.messaging options

| Option | Default | Effect |
|--------|---------|--------|
| `rabbit_transient_quorum_queue` | `False` (planned default `True`) | Declare reply/fanout queues as quorum queues instead of classic |
| `use_queue_manager` | `False` | Stable queue names across process restarts; queue reuse avoids Erlang atom exhaustion |
| `rabbit_transient_queues_ttl` | `1800` | `x-expires` on reply/fanout queues; with streams, `x-max-age`; `0` disables |
| `rabbit_stream_fanout` | `False` | One stream per fanout exchange instead of one queue per subscriber |
| `rabbit_qos_prefetch_count` | `0` | Prefetch limit; must be greater than `0` for stream fanout |

These are **client-side (oslo.messaging) options**. They are set in the
OpenStack service configuration, not in the `RabbitMq` CR.

## Comparison

| Dimension | Transient quorum queues | Stream fanout |
|-----------|-------------------------|---------------|
| Broker objects per exchange | 1 queue per subscriber | 1 stream |
| Copies of a fanout message | `N subscribers x RF 3` | `RF 3` total |
| Raft groups per exchange | `N` | `1` |
| Publish cost | Grows linearly with subscribers | Flat |
| Metadata and processes | Per queue (segments, WAL, process, file handles) | Per exchange |
| Retention | Per-queue `x-expires` | Shared size/age cap via policy |
| Consumer restart | Queue backlog delivered until TTL | Consumer attaches at `last`; messages published while down are skipped |
| Delivery semantics | ack/requeue, dead-lettering per queue | Offset-based; no ack/requeue |
| Cleanup | `x-expires`; orphaned queues possible | Policy truncation; no queue churn |
| Node-loss behaviour | Leader per queue; a lost node affects a subset of queues | One leader per exchange; one election affects all of its subscribers |

### What stream fanout gains

1. **Queue-count reduction.** The number of queues, raft groups and related
   broker objects becomes proportional to the number of exchanges rather than
   to subscribers. This is the main scaling benefit for neutron, which has many
   agents and fanout topics.
2. **Removal of fanout write amplification.** A message published to a fanout
   exchange is currently appended to every subscriber queue (each with three
   replicas). A stream appends once and replicates three times regardless of
   subscriber count.
3. **Lower recovery cost.** Fewer raft groups means less work during restarts,
   leader elections and `pause_minority` recovery.
4. **No queue churn or orphan-queue accumulation.** Subscriber queues are
   created and deleted as services and agents restart; streams are long-lived
   and bounded by retention policy.
5. **Predictable capacity per exchange.** One `max-length-bytes`/`max-age`
   policy bounds storage instead of N independent queue backlogs.

### What stream fanout gives up

1. **No per-consumer backlog across process restarts.** With a queue manager,
   transient quorum queues retain messages for a subscriber that is down and
   deliver them when it returns. A stream consumer starts at `last` and does not
   replay messages published during its downtime. Each service must be checked
   for reliance on this behaviour. Most fanout traffic is cache invalidation or
   state sync with a periodic resync fallback, but neutron state updates are
   the sensitive case.
2. **Shared retention.** A slow consumer cannot keep its own copy. When the
   stream truncates (size cap or `x-max-age`), all consumers lose that data.
3. **Queue semantics are not available.** No ack/requeue, dead-lettering,
   priority or per-message TTL. Delivery is effectively at-most-once across
   consumer restarts. This is acceptable for fanout notifications, not for work
   queues.
4. **Retention configuration coupling.** With `rabbit_stream_fanout=True`,
   `rabbit_transient_queues_ttl` sets `x-max-age`. Setting it to `0` disables
   age retention, so a size cap (`max-length-bytes`) is mandatory to prevent
   unbounded growth. The large-scale guide sets TTL to `0` and relies on the
   size policy.
5. **Streams persist when a topic is retired.** The stream queue is not deleted
   on disconnect. With TTL `0` it is bounded only by the size policy, and
   removing a retired stream is a manual operation.
6. **Different observability.** Queue depth/TTL metrics do not map directly to
   stream offsets and segments. Dashboards and alerts need stream-aware
   queries.

## Resilience to node loss

Streams are replicated with Raft, like quorum queues. The default replication
factor is 3. With a three-node cluster and replication factor 3, losing one
node leaves two of three replicas, which is still a quorum:

| Cluster nodes | Stream RF | One node lost | Result |
|---------------|-----------|---------------|--------|
| 3 | 3 | 2/3 | Stream available; new leader elected; no loss of replicated data |
| 3 | 2 | 1/2 | No quorum; stream unavailable |
| 3 | 1 | 0/1 | Data unavailable or lost |
| 1 | 3 (capped by cluster size) | 0/1 | Outage; no redundancy |
| 3 | 3, second node also lost | 1/3 | No quorum until a replica returns |

The same conditions apply as for quorum queues: the cluster must have at least
three nodes (an odd number), the replication factor must remain 3, and a second
failure before the first node returns removes quorum.

### Operator behaviour relevant to this

- `spec.replicas` defaults to `1`
  (`apis/rabbitmq/v1beta1/rabbitmq_types.go:160-164`,
  `internal/rabbitmq/statefulset.go:48-51`). A single-node cluster has no
  node-loss resilience regardless of queue type. Stream HA requires
  `replicas: 3` (1, 3 and 5 are the tested values; odd numbers are required for
  a well-defined quorum).
- Scaling down is rejected by the validating webhook
  (`apis/rabbitmq/v1beta1/rabbitmq_webhook.go:286-309`).
- `cluster_partition_handling = pause_minority` is set
  (`internal/rabbitmq/configmap.go:106`), so an isolated minority partition
  pauses instead of serving stale data.
- RabbitMQ 4.x uses `queue_leader_locator = balanced`
  (`internal/rabbitmq/configmap.go:121-125`), spreading leaders across nodes.
- The PreStop hook waits for quorum safety and drains before terminating
  (`internal/rabbitmq/statefulset.go:415-420`), so graceful rolling restarts do
  not drop below quorum.

Stream fanout does not change these requirements; it adds one leader-election
per exchange instead of one per subscriber queue.

## Configuration

### Operator-managed policies

Setting `spec.queueType: QuorumStreams` on the `RabbitMq` CR makes the operator
create two `RabbitMQPolicy` resources in the cluster namespace. Both are owned
by the `RabbitMq` resource and reconciled by the policy controller:

| Resource | Broker policy | Pattern | Apply to | Definition |
|----------|---------------|---------|----------|------------|
| `<cluster>-stream-fanout` | `stream-fanout` | `.*_fanout$` | `streams` | `max-length-bytes: 15000000`, `stream-max-segment-size-bytes: 5000000` |
| `<cluster>-fanout-queue-cleanup` | `fanout-queue-cleanup` | `.*_fanout_.*` | `queues` | `expires: 3600000` |

The first policy applies only to stream queues and its pattern matches only the
stream queue `{topic}_fanout`, so the stream-specific definition is not applied
to per-subscriber queues. The second applies to all queue types because the
legacy fanout queues may be classic or quorum depending on when they were
created; its pattern matches the legacy per-subscriber queues
`{topic}_fanout_{unique}` and deletes them after one hour without a consumer,
removing the queues left behind once clients switch to stream fanout. Queues
still in use have a consumer and are not affected. The values above are
prototype defaults; size them for the deployment before production use.

The cleanup policy covers fanout queues only. Reply queues (`reply_*`) and
per-process RPC server-target queues (`<service>.<uuid>`) are not matched;
create a separate `RabbitMQPolicy` for those if they also need expiry. Both
operator-managed policies are created in the default `/` vhost.

`QuorumStreams` is quorum-based for regular, reply and RPC queues: the
TransportURL secret still advertises `quorumqueues=true`, which makes clients
set `rabbit_transient_quorum_queue=True`. Enabling `rabbit_stream_fanout`
remains a client-side change (see below). Switching to `QuorumStreams` from
`Mirrored` triggers the same storage wipe as `Mirrored` → `Quorum`. Switching
between `Quorum` and `QuorumStreams` does not require a wipe; the operator adds
or removes the policies.

### TransportURL secret handoff

The `TransportURL` secret distinguishes the two quorum-based modes so service
operators can pick up the change:

| Key | Mirrored | Quorum | QuorumStreams |
|-----|----------|--------|---------------|
| `quorumqueues` | absent | `true` | `true` |
| `streamfanout` | absent | absent | `true` |

Service operators currently read `quorumqueues` to render
`rabbit_transient_quorum_queue=true`. When `streamfanout` is `true` they should
additionally render `rabbit_stream_fanout=true` and a non-zero
`rabbit_qos_prefetch_count`. `streamfanout` is additive: consumers that do not
know the key ignore it, so existing operators keep working after the cluster is
switched to `QuorumStreams`. `TransportURL.Status.QueueType` also carries
`QuorumStreams`.

### Broker: stream policy

The large-scale guide applies a policy to all `*_fanout*` queues to bound
stream size and segment size. With `spec.queueType: QuorumStreams` the operator
creates an equivalent policy automatically, anchored to `_fanout$` so it does
not match per-subscriber queues; the manifest below is the manual equivalent:

```yaml
apiVersion: rabbitmq.openstack.org/v1beta1
kind: RabbitMQPolicy
metadata:
  name: stream-fanout
spec:
  rabbitmqClusterName: rabbitmq
  name: stream-fanout
  pattern: ".*_fanout$"
  applyTo: streams
  priority: 0
  definition:
    max-length-bytes: 15000000
    stream-max-segment-size-bytes: 5000000
```

Notes:

- `max-length-bytes` is the total retained bytes per stream (~14.3 MiB with
  the guide's value). Retention is applied per segment, so keep
  `stream-max-segment-size-bytes` small relative to the cap.
- The policy is required when `rabbit_transient_queues_ttl=0`; otherwise the
  stream has neither age nor size limit.
- The policy matches the stream queue name `{topic}_fanout`.
- `applyTo: streams` requires RabbitMQ 3.12 or newer.
- `RabbitMQPolicy` accepts an arbitrary policy `Definition` as JSON
  (`apis/rabbitmq/v1beta1/rabbitmqpolicy_types.go:40-58`). The existing sample
  is `config/samples/rabbitmq_v1beta1_rabbitmqpolicy.yaml`; policy creation in
  KUTTL is covered by
  `test/kuttl/tests/rabbitmq-resources/02-create-user-and-policy.yaml`.

### Clients: oslo.messaging

Apply to every OpenStack service that consumes fanout notifications (nova,
neutron, and any other service using notifications):

```ini
[oslo_messaging_rabbit]
rabbit_stream_fanout = True
rabbit_qos_prefetch_count = <N>        # must be > 0
rabbit_transient_quorum_queue = True   # required by stream fanout
rabbit_transient_queues_ttl = 0        # disables x-max-age; size policy is mandatory
use_queue_manager = True               # independent of streams; recommended
```

Choose `rabbit_qos_prefetch_count` from the expected message rate and consumer
processing time; any value greater than zero satisfies the client requirement.

These settings live in the service configuration managed by
openstack-operator/EDPM. The infra-operator does not render them.

### Optional: native stream protocol ports

`internal/rabbitmq/service.go:89-92` defines `5552`/`5551` for the native
stream protocol, but no Service exposes them. oslo.messaging stream fanout uses
AMQP 0-9-1 with `x-queue-type: stream`, so those ports are not required for
this feature. They are only needed for clients using the native stream
protocol; adding them to the client Service is a separate change.

## Implementation plan

### Phase 1: Preconditions

- [ ] Confirm the deployed RabbitMQ version is 3.9 or later (current
      deployments on 4.x satisfy this).
- [ ] Confirm the oslo.messaging version shipped by the target OpenStack
      release supports `rabbit_stream_fanout` and the associated queue manager.
      The option and semantics described here were read from current
      `oslo_messaging/_drivers/impl_rabbit.py`; verify against the release in
      use.
- [ ] Confirm every RabbitMQ cluster used for fanout has `replicas: 3` (or 5)
      if HA is expected.

### Phase 2: Broker-side support

- [x] Decide whether the stream policy is shipped as a sample only or applied
      by default by openstack-operator for RabbitMQ clusters. Applied by the
      operator when `spec.queueType` is `QuorumStreams` (see
      [Operator-managed policies](#operator-managed-policies)).
- [x] Add the `RabbitMQPolicy` object from the section above to the deployment
      manifests. Implemented as owned `RabbitMQPolicy` resources created by the
      `RabbitMq` controller.
- [ ] Add a KUTTL case that creates the policy and asserts it is present on the
      broker (follow `test/kuttl/tests/rabbitmq-resources/`).
- [ ] If native stream clients are required, add `5552`/`5551` to the client
      Service; otherwise no Service change is needed.

### Phase 3: Client rollout

- [ ] Update each service operator to read `streamfanout` from the
      `TransportURL` secret and render `rabbit_stream_fanout=True` and a
      non-zero `rabbit_qos_prefetch_count` in addition to the quorum queue
      options.
- [ ] Apply the oslo.messaging options to the service configuration.
- [ ] Roll services one at a time. Mixed versions are safe as long as every
      service sets the required options; a service that enables
      `rabbit_stream_fanout` without `rabbit_transient_quorum_queue=True` or
      `rabbit_qos_prefetch_count > 0` will fail at startup.
- [ ] Verify fanout delivery after each service restart.

### Phase 4: Validation

- [ ] Confirm queue count drops: one `{topic}_fanout` stream per fanout
      exchange instead of one queue per subscriber. Use
      `rabbitmqctl list_queues name type` or the management API `/api/streams`
      endpoint.
- [ ] Confirm each stream has three replicas (management UI Streams view or
      stream CLI) on a three-node cluster.
- [ ] Confirm the stream policy is attached (`rabbitmqctl list_policies`).
- [ ] Node-loss test: stop one RabbitMQ pod. Verify the stream remains
      available, consumers reconnect, and the stream recovers a full replica
      set after the pod returns.
- [ ] Consumer-restart test: stop one service, publish fanout messages, restart
      the service, and record whether the messages are delivered. Streams are
      expected to skip them; this confirms the semantic change and validates
      whether the service tolerates it.
- [ ] Retention test: publish above the `max-length-bytes` cap with a slow or
      stopped consumer and verify truncation occurs without affecting other
      consumers.

### Phase 5: Rollback

- [ ] Set `rabbit_stream_fanout=False` and restart the service. oslo.messaging
      reverts to per-subscriber queues.
- [ ] Remove the now-unused `{topic}_fanout` streams, or leave them bounded by
      the size policy. They are not deleted automatically when TTL is `0`.
- [ ] The stream policy can remain in place; it does not match the
      per-subscriber queue names.

## Open questions and risks

1. **Per-consumer backlog dependence.** Does any service require fanout
   messages published while it was down? This is the main functional risk.
   Answer it per service before rollout.
2. **Retention sizing.** The guide's 15 MB cap is a starting point. Size it as
   peak fanout rate multiplied by the longest acceptable consumer lag, rounded
   up to whole segments.
3. **Shared truncation.** A burst or a single slow consumer can cause all
   consumers of an exchange to lose history beyond the cap. Consumers that stay
   attached and keep up are unaffected.
4. **Retired topics.** Streams for removed exchanges remain until deleted
   manually when `rabbit_transient_queues_ttl=0`.
5. **Observability.** Existing queue-depth and TTL dashboards will not show
   stream lag. Stream offset lag and segment counts need to be added.
6. **Blast radius.** A stream leader election affects all subscribers of that
   exchange at once, although there are fewer elections overall.
7. **Prefetch value.** No default is proposed here; it depends on message rate
   and processing time per service.

## References

- OpenStack large-scale guide, RabbitMQ configuration:
  <https://docs.openstack.org/large-scale/journey/configure/rabbitmq.html>
- oslo.messaging RabbitMQ driver (option definitions and fanout behaviour):
  `oslo_messaging/_drivers/impl_rabbit.py`
- RabbitMQ stream documentation:
  <https://www.rabbitmq.com/docs/streams>
- RabbitMQ quorum queues and replication:
  <https://www.rabbitmq.com/docs/quorum-queues>
