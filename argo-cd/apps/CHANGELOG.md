# Changelog

## [0.33.1](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.33.0...catalog-v0.33.1) (2027-01-01)


### Bug Fixes

* **deps:** update etcd docker tag to v0.9.4 ([a1e3123](https://github.com/this-is-tobi/ohmlab/commit/a1e3123e6de3e7ef7a05b5e4eb6e015dabdf3335))
* **deps:** update helm release loki to v22.8.4 ([bc27d29](https://github.com/this-is-tobi/ohmlab/commit/bc27d291f234f1f704f4889789056c299f7d6b3c))
* **deps:** update keycloak docker tag to v0.24.6 ([c9c0628](https://github.com/this-is-tobi/ohmlab/commit/c9c062899a75689fb5f3389ebcc7293a636bf52a))
* **deps:** update valkey docker tag to v0.28.4 ([4859720](https://github.com/this-is-tobi/ohmlab/commit/4859720941e6cbd01f67e138571ebe6d3aeb8972))

## [0.33.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.32.2...catalog-v0.33.0) (2026-12-29)


### Features

* **deps:** update docker.gitea.com/gitea docker tag to v29 ([4833017](https://github.com/this-is-tobi/ohmlab/commit/4833017b9ca6dc5f637421da6ce6a2e5633d7854))


### Bug Fixes

* **deps:** update cnpg postgres images ([9433613](https://github.com/this-is-tobi/ohmlab/commit/9433613ac6ea302c9f06bd9923c4a62576572625))
* **deps:** update helm release loki to v22.8.1 ([8de601a](https://github.com/this-is-tobi/ohmlab/commit/8de601adfe2efa009effa666182f81375c7ae302))
* **deps:** update kube-prometheus-stack docker tag to v96.11.2 ([8a79c39](https://github.com/this-is-tobi/ohmlab/commit/8a79c39269461a34c3fb3845d0ec1d6e9a429871))

## [0.32.2](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.32.1...catalog-v0.32.2) (2026-12-27)


### Bug Fixes

* **deps:** update backup-utils docker tag to v2.6.6 ([912003b](https://github.com/this-is-tobi/ohmlab/commit/912003bb5b7bd2a3cef6999bf7cc7c8dc73dd71c))
* **deps:** update helm release argo-cd to v10.20.14 ([3da6c4c](https://github.com/this-is-tobi/ohmlab/commit/3da6c4c300ea003caa6a06b4660b3d89a35ce956))
* **deps:** update helm release loki to v22.8.0 ([52fbf30](https://github.com/this-is-tobi/ohmlab/commit/52fbf309984d1ecb9852e1ffc4172663a294efb4))
* **deps:** update homepage docker tag to v0.4.2 ([ac821da](https://github.com/this-is-tobi/ohmlab/commit/ac821dae0e95470ec7a6321328c82bab0e93f3f7))
* **deps:** update kube-prometheus-stack docker tag to v96.11.0 ([81ca75d](https://github.com/this-is-tobi/ohmlab/commit/81ca75ddc707c622a51e32586ce08e5c0f04f760))
* **deps:** update system-upgrade-controller docker tag to v0.1.4 ([496baf5](https://github.com/this-is-tobi/ohmlab/commit/496baf5f28a47e31c7ccfa4b72714fa56c6a60f1))
* **deps:** update vso-utils docker tag to v2.4.3 ([cd8a10c](https://github.com/this-is-tobi/ohmlab/commit/cd8a10c43909bb2afc3f56a1e8f23b25b2781d73))

## [0.32.1](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.32.0...catalog-v0.32.1) (2026-12-25)


### Bug Fixes

* **deps:** update helm release coder to v2.40.4 ([18d40e9](https://github.com/this-is-tobi/ohmlab/commit/18d40e94702c0b5ce37d7da617695c2dd23f9af9))
* **deps:** update helm release loki to v22.6.1 ([ecc73e4](https://github.com/this-is-tobi/ohmlab/commit/ecc73e4c6633b05f8633314709afe4f94d9c943f))
* **deps:** update helm release loki to v22.7.0 ([d0485ae](https://github.com/this-is-tobi/ohmlab/commit/d0485ae75cf1af6ebb1881ae083289f1d46319b7))
* **deps:** update helm release traefik to v43.4.0 ([50c99c9](https://github.com/this-is-tobi/ohmlab/commit/50c99c924b1d4b20b424e3fad12cd858f1600789))
* **deps:** update kube-prometheus-stack docker tag to v96.9.5 ([13a51d7](https://github.com/this-is-tobi/ohmlab/commit/13a51d7095d7dcdc3cabcf969f045e471cb4cb62))
* **deps:** update valkey docker tag to v0.28.2 ([86e5316](https://github.com/this-is-tobi/ohmlab/commit/86e5316f2134a2df4693391f9d295aa1542db43c))

## [0.32.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.31.0...catalog-v0.32.0) (2026-12-23)


### Features

* **alerts:** give every alert a runbook ([10cc42d](https://github.com/this-is-tobi/ohmlab/commit/10cc42d8535553aed2b57bffc64613855ecb882c))
* **argocd-agent:** add the app that runs a remote cluster's agent ([07c361f](https://github.com/this-is-tobi/ohmlab/commit/07c361fbb5a11c49ca24d0e5c94b68b46c967bee))
* **argocd-agent:** alert when a remote cluster is away ([880e60e](https://github.com/this-is-tobi/ohmlab/commit/880e60ed29b3b056079572dc18c910751200b5df))
* **ci:** check the clusters that go through an agent ([ab73632](https://github.com/this-is-tobi/ohmlab/commit/ab7363214d5ec537720c5ead243d2506e06b9d1c))
* **cli:** end a remote cluster's access ([e26646a](https://github.com/this-is-tobi/ohmlab/commit/e26646ae3027f51e16e72e8d0c29ec279305546a))
* **instance-manager:** send an instance to a cluster by its name ([7be35fe](https://github.com/this-is-tobi/ohmlab/commit/7be35feb9797868c0a3dad3cba12bc2c5ac45657))
* **prometheus-stack:** send readable alert messages to mattermost ([3b46454](https://github.com/this-is-tobi/ohmlab/commit/3b464548dd61e7fe684788fbeb026d453f0b6d51))
* **vault-operator:** issue the certificates of argocd-agent clusters ([bacea43](https://github.com/this-is-tobi/ohmlab/commit/bacea43eb23a0c084347dae9798cb98e98e54e09))


### Bug Fixes

* **argo-cd:** give the liveness probes the time argo cd's own manifests do ([11dbb8d](https://github.com/this-is-tobi/ohmlab/commit/11dbb8dc8a398131c0633f4159639a086be9f4d8))
* **argocd-agent:** give the remote argo cd no address ([7b5517f](https://github.com/this-is-tobi/ohmlab/commit/7b5517fae17e43be505a111326d22b774951b494))
* **deps:** update ghcr.io/this-is-tobi/ohmlab/controller docker tag to v0.13.0 ([5dcb109](https://github.com/this-is-tobi/ohmlab/commit/5dcb109c983d43dd428ebf0b1f75998cc3c735f2))
* **deps:** update helm release coder to v2.40.3 ([17fbd11](https://github.com/this-is-tobi/ohmlab/commit/17fbd117e2ff83874ff863c0e098d1d1cf524618))
* **deps:** update kube-prometheus-stack docker tag to v96.9.3 ([9b0ee8d](https://github.com/this-is-tobi/ohmlab/commit/9b0ee8d67cf89979e91d1ad3939bcfe539ada48a))
* **deps:** update kube-prometheus-stack docker tag to v96.9.4 ([6d4bd54](https://github.com/this-is-tobi/ohmlab/commit/6d4bd540b5fce03f8af008a006af2eb0392c0926))
* **deps:** update valkey docker tag to v0.28.1 ([d0e14f2](https://github.com/this-is-tobi/ohmlab/commit/d0e14f21a589fabb8ace3e37e33683f21c19fbd4))
* **instance-manager:** retry a failed sync for half an hour ([749eb31](https://github.com/this-is-tobi/ohmlab/commit/749eb31f68bc3cce8d4f0813a94c50dd01052108))

## [0.31.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.30.0...catalog-v0.31.0) (2026-12-22)


### Features

* **deps:** update docker.gitea.com/gitea docker tag to v28 ([e42a656](https://github.com/this-is-tobi/ohmlab/commit/e42a656af7849999b723aed65c6e41e6e79df61c))
* **rustfs:** let the replica change its passwords and its prefix together ([7ec791e](https://github.com/this-is-tobi/ohmlab/commit/7ec791e06ef992ad0641c1e3e3dd7ef6ac371260))
* **vault:** record requests in an audit log ([983aefb](https://github.com/this-is-tobi/ohmlab/commit/983aefb58179ed6706a410e76a1c1600ab7c0c73))


### Bug Fixes

* **deps:** update cnpg postgres images ([0ef87ae](https://github.com/this-is-tobi/ohmlab/commit/0ef87aeace2d05cf7bf36903ebbdc6efac462a23))
* **deps:** update dependency hashicorp/vault to v2.2.3 ([22cf9a8](https://github.com/this-is-tobi/ohmlab/commit/22cf9a8fab513fc008ae8267059c98383dd0ed4d))
* **deps:** update ghcr.io/bank-vaults/bank-vaults docker tag to v1.34.0 ([d4d6333](https://github.com/this-is-tobi/ohmlab/commit/d4d63330a8cd0b341344dcfda39621629c4b702f))
* **deps:** update ghcr.io/this-is-tobi/mirror/outline docker tag to v1.14.0 ([7b39125](https://github.com/this-is-tobi/ohmlab/commit/7b3912526d468bb21db5a0115f9015b79520fb45))
* **deps:** update ghcr.io/this-is-tobi/mirror/outline docker tag to v1.14.1 ([14dd25d](https://github.com/this-is-tobi/ohmlab/commit/14dd25d5b79f7b400e0f3fcff30cf333f7e4e9b7))
* **deps:** update ghcr.io/this-is-tobi/ohmlab/controller docker tag to v0.12.0 ([58d1182](https://github.com/this-is-tobi/ohmlab/commit/58d118254fb5800b3f9aafe806004d2bf5379c92))
* **deps:** update helm release argo-cd to v10.20.13 ([7d7f0e3](https://github.com/this-is-tobi/ohmlab/commit/7d7f0e347a63ab81d8bd11b2626628444e0689fc))
* **deps:** update helm release argo-workflows to v2.0.23 ([b140cff](https://github.com/this-is-tobi/ohmlab/commit/b140cff225f69323bc3be314449c6547f83406c9))
* **deps:** update helm release teleport-cluster to v19.1.0 ([9116600](https://github.com/this-is-tobi/ohmlab/commit/9116600f239b95b430df481be232dc437d302bd9))
* **deps:** update helm release vaultwarden to v0.46.5 ([2830919](https://github.com/this-is-tobi/ohmlab/commit/2830919dbeb4352ac59ae9c70c661a3dfe7afd71))
* **deps:** update keycloak docker tag to v0.24.4 ([3ad5315](https://github.com/this-is-tobi/ohmlab/commit/3ad53159a175d71da77161fbfaa656b7654387d3))
* **deps:** update valkey docker tag to v0.27.1 ([686dcf4](https://github.com/this-is-tobi/ohmlab/commit/686dcf4162ebab657aab3a2ea3ab396a5c3be4cc))
* **deps:** update vault-operator docker tag to v1.25.0 ([587de9b](https://github.com/this-is-tobi/ohmlab/commit/587de9bc4287b993935c6a95406daae0937c0819))
* **gitea:** run 1.27.3 for its security fixes ([70c7686](https://github.com/this-is-tobi/ohmlab/commit/70c76862440dda6f06fd08d855010577d9fef057))
* **vault:** keep the pods on different nodes ([dbd3d1f](https://github.com/this-is-tobi/ohmlab/commit/dbd3d1f193460b96259c0352ae5e6177703bcba5))
* **vault:** match a renamed vault's pods in its disruption budget ([4eb4fa5](https://github.com/this-is-tobi/ohmlab/commit/4eb4fa53a5adcb6a4f8c0adf16be4d478509a33e))

## [0.30.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.29.0...catalog-v0.30.0) (2026-12-20)


### Features

* **k3s:** add an app that writes the secret k3s uploads etcd snapshots with ([17582f9](https://github.com/this-is-tobi/ohmlab/commit/17582f980eeab4beda322c13334041f081f46958))
* **longhorn:** back volumes up to the backups store through a volumes claim ([8b81093](https://github.com/this-is-tobi/ohmlab/commit/8b8109332f9902a993944ef7d808d28a75b1878a))
* **storage:** let a store admit the nodes themselves ([447b203](https://github.com/this-is-tobi/ohmlab/commit/447b203c3d01d62345b0c517159ca7b1b9c4a347))


### Bug Fixes

* **deps:** update kube-prometheus-stack docker tag to v96.9.1 ([b5a0899](https://github.com/this-is-tobi/ohmlab/commit/b5a0899b296b66d9e8a64df9dbe7cdef385e2905))
* **k3s:** write the bucket lookup type in a form the instance checks follow ([e7d5138](https://github.com/this-is-tobi/ohmlab/commit/e7d5138db075cbca23d42fa2cf78a496eba6f192))
* **storage:** validate an instance that has a cloud replica ([a479fa7](https://github.com/this-is-tobi/ohmlab/commit/a479fa7c27bc6f4727f1c94427626d746ce0142a))

## [0.29.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.28.1...catalog-v0.29.0) (2026-12-19)


### Features

* **longhorn:** let a storage class put new volumes in recurring-job groups ([14d904a](https://github.com/this-is-tobi/ohmlab/commit/14d904ac4a55784955f9edbdf513a878e1f83b7d))


### Bug Fixes

* **argo-cd:** lower the tenant controller's cpu request and widen the redis sidecars' limits ([2a9aa89](https://github.com/this-is-tobi/ohmlab/commit/2a9aa89222e32d19bc5dc7f3a2cb76bb2fa3ab8e))
* **cilium:** raise the agent's memory request and limit ([f25f386](https://github.com/this-is-tobi/ohmlab/commit/f25f38674efe825c3fa12aa2d72fa0575c4b77a9))
* **crowdsec:** give postgres a one-core cpu limit ([aec8a97](https://github.com/this-is-tobi/ohmlab/commit/aec8a977ae98fe2a3db182377bc9e163d649a6c9))
* **deps:** update ghcr.io/this-is-tobi/ohmlab/controller docker tag to v0.11.9 ([66f5ac9](https://github.com/this-is-tobi/ohmlab/commit/66f5ac93131d8a55202bd6936eb1ab718ff83b8f))
* **deps:** update helm release loki to v22.6.0 ([7ceb7f4](https://github.com/this-is-tobi/ohmlab/commit/7ceb7f4889fd6ce799f9cb9672aa56add4d6958a))
* **deps:** update helm release mattermost-team-edition to v6.6.116 ([eedcd85](https://github.com/this-is-tobi/ohmlab/commit/eedcd850903280e4a1bf256f24a6417a557b1ad8))
* **deps:** update helm release rustfs to v1.1.0 ([11bf821](https://github.com/this-is-tobi/ohmlab/commit/11bf8214b22845d8897c9ace738e664d3030a2ed))
* **deps:** update kube-prometheus-stack docker tag to v96.9.0 ([a37a8d3](https://github.com/this-is-tobi/ohmlab/commit/a37a8d322c20a1d046e6581c6598915e343f52e2))
* **gitea:** give postgres a one-core cpu limit ([7002c0f](https://github.com/this-is-tobi/ohmlab/commit/7002c0fa9f75026c8bc89a32252c6fac69261d7d))
* **gitea:** lower gitea's cpu request and raise valkey's ([c16790d](https://github.com/this-is-tobi/ohmlab/commit/c16790d33bfd03fcd9238d457f80d473477b033c))
* **keycloak:** give postgres a one-core cpu limit ([98f5930](https://github.com/this-is-tobi/ohmlab/commit/98f59300f90e9aa957a9b953d792e0216953dea0))
* **keycloak:** trade cpu request for a two-core limit and a longer startup budget ([0a7c602](https://github.com/this-is-tobi/ohmlab/commit/0a7c6025bf8429ddb750709d3f7eba173321f297))
* **mattermost:** give postgres a one-core cpu limit ([cb00f68](https://github.com/this-is-tobi/ohmlab/commit/cb00f68bb052c1ed6a340f8ebf48c3d5fa900707))
* **mattermost:** lower the cpu request to its use ([8b25144](https://github.com/this-is-tobi/ohmlab/commit/8b251443ed09b5af58d5d48ac7edab6a7476fb5a))
* **resources:** give grafana, crowdsec and trust-manager memory headroom ([b053ef7](https://github.com/this-is-tobi/ohmlab/commit/b053ef7836ec74a8875108a04b65c60c4a510826))
* **rustfs:** change the data volume's ownership only when its root differs ([b63fe6d](https://github.com/this-is-tobi/ohmlab/commit/b63fe6daccd87da07351de7705081501c21e22b1))
* **rustfs:** lower the default cpu request ([fc871c5](https://github.com/this-is-tobi/ohmlab/commit/fc871c5708030b3bbb432188caaa0d30f869e7f6))
* **traefik:** size memory and cpu to the measured use ([f2c2c19](https://github.com/this-is-tobi/ohmlab/commit/f2c2c1978579f07fc03ab390bffa04e810f1e99c))
* **vault-operator:** lower the vault pods' cpu requests to their use ([833e120](https://github.com/this-is-tobi/ohmlab/commit/833e120146b1ac1479bf9c8a9ecfa15876b13e92))


### Performance Improvements

* **prometheus-stack:** drop control-plane series no rule or dashboard reads ([03a772c](https://github.com/this-is-tobi/ohmlab/commit/03a772cf4c29aa9183f617b309f2a537e61f2b6c))

## [0.28.1](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.28.0...catalog-v0.28.1) (2026-12-18)


### Bug Fixes

* **deps:** update helm release loki to v22.4.1 ([a03a7c8](https://github.com/this-is-tobi/ohmlab/commit/a03a7c88b42ff3afe178652c7286999ef17fc4fd))
* **deps:** update kube-prometheus-stack docker tag to v96.8.1 ([7db925b](https://github.com/this-is-tobi/ohmlab/commit/7db925ba48ecf6946a88cab139028309959ae77a))
* **deps:** update vso-utils docker tag to v2.4.2 ([d87b29f](https://github.com/this-is-tobi/ohmlab/commit/d87b29f18accc68e3767c1676b595d138126bc25))

## [0.28.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.27.0...catalog-v0.28.0) (2026-12-18)


### Features

* **crowdsec:** scrape the gateway's engine and firewall bouncer ([0669c19](https://github.com/this-is-tobi/ohmlab/commit/0669c199fca611a241cdcc1738104fd4b68a70ad))
* **falco:** add falco as an optional runtime detection app ([9e403a8](https://github.com/this-is-tobi/ohmlab/commit/9e403a84a38917fab1eddd8504b4bb8b28d39c56))


### Bug Fixes

* **deps:** update backup-utils docker tag to v2.6.5 ([d5e6c72](https://github.com/this-is-tobi/ohmlab/commit/d5e6c72ec3da51ada71665ecc2dc6246d7ccc3c9))
* **deps:** update ghcr.io/this-is-tobi/ohmlab/controller docker tag to v0.11.8 ([2d31b64](https://github.com/this-is-tobi/ohmlab/commit/2d31b64953745cad59ddfb5c6b39bcb199e5ce9a))
* **deps:** update helm release cert-manager to v1.22.0 ([bdfce45](https://github.com/this-is-tobi/ohmlab/commit/bdfce45e21487ce39aea7bbdd1262492f3d9b48a))
* **deps:** update helm release loki to v22.4.0 ([b23869e](https://github.com/this-is-tobi/ohmlab/commit/b23869e1fd25848551def2326fbd94858e66e67a))
* **deps:** update homepage docker tag to v0.4.1 ([5c59954](https://github.com/this-is-tobi/ohmlab/commit/5c59954d70165aa2bb47d7f0bb8572f8c6173a7e))
* **deps:** update kube-prometheus-stack docker tag to v96.6.0 ([441391f](https://github.com/this-is-tobi/ohmlab/commit/441391f5161d4666355581fb7d3d3728a848e178))
* **deps:** update kube-prometheus-stack docker tag to v96.7.0 ([2cf5a2f](https://github.com/this-is-tobi/ohmlab/commit/2cf5a2feb3d616e023f2ff545d547fe1d4e654f7))
* **deps:** update system-upgrade-controller docker tag to v0.1.3 ([7b660e1](https://github.com/this-is-tobi/ohmlab/commit/7b660e1cbbb74d3b38fcbeb2e82be9b411a3b368))

## [0.27.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.26.3...catalog-v0.27.0) (2026-12-17)


### Features

* **crowdsec:** add a grafana dashboard and enforcement alerts ([6c04ecb](https://github.com/this-is-tobi/ohmlab/commit/6c04ecb5de2eedb781d0b17004e3143bef31c7fd))
* **crowdsec:** let grafana read the crowdsec database through a role limited to its activity tables ([99187b5](https://github.com/this-is-tobi/ohmlab/commit/99187b57b78bf351d2b6fcfec2542a89571b96e9))


### Bug Fixes

* **deps:** update dependency maxlerebourg/crowdsec-bouncer-traefik-plugin to v1.8.5 ([5de447e](https://github.com/this-is-tobi/ohmlab/commit/5de447e252458a50ff035f71917de5ae82b7973e))
* **deps:** update ghcr.io/actions/actions-runner docker tag to v2.339.1 ([04cf9fa](https://github.com/this-is-tobi/ohmlab/commit/04cf9fabecddc2f074a5e2e32d2e4958d53721f1))
* **deps:** update ghcr.io/this-is-tobi/ohmlab/controller docker tag to v0.11.7 ([f4c7d62](https://github.com/this-is-tobi/ohmlab/commit/f4c7d629960eb29e486c3c9aa85acad004132170))
* **deps:** update helm release cert-manager to v1.21.4 ([f843b3b](https://github.com/this-is-tobi/ohmlab/commit/f843b3b8845d12876e3e7dddd417b31f851fa2d2))
* **deps:** update helm release cilium to v1.20.6 ([f7f1a8a](https://github.com/this-is-tobi/ohmlab/commit/f7f1a8aa6819bb785109a40adf5859a3e361a5c4))
* **deps:** update helm release loki to v22.3.0 ([fa18447](https://github.com/this-is-tobi/ohmlab/commit/fa18447b13c0e5c2896d3cd4db0c87ee94258868))
* **deps:** update helm release mattermost-team-edition to v6.6.115 ([74e8c99](https://github.com/this-is-tobi/ohmlab/commit/74e8c99519f09048a3793eb9c882984a7b0da050))
* **deps:** update helm release traefik to v43.3.1 ([3b74397](https://github.com/this-is-tobi/ohmlab/commit/3b7439722b39698f4020e96b8546d57b9731be1a))
* **deps:** update kube-prometheus-stack docker tag to v96.5.0 ([0065679](https://github.com/this-is-tobi/ohmlab/commit/00656796207819357b139be56fe881aafce51ea8))

## [0.26.3](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.26.2...catalog-v0.26.3) (2026-12-16)


### Bug Fixes

* **deps:** update ghcr.io/this-is-tobi/ohmlab/controller docker tag to v0.11.6 ([6f888f9](https://github.com/this-is-tobi/ohmlab/commit/6f888f9115fe99a9d35c8b8e98d786897540eda6))
* **deps:** update helm release mattermost-team-edition to v6.6.114 ([e437b23](https://github.com/this-is-tobi/ohmlab/commit/e437b237a70da2f4710145aa5c6d6d509e0946f9))

## [0.26.2](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.26.1...catalog-v0.26.2) (2026-12-16)


### Bug Fixes

* **crowdsec:** pin the engine and its side images ([8b1f003](https://github.com/this-is-tobi/ohmlab/commit/8b1f0030188781c7135bd838c178e12abe332558))
* **deps:** update helm release argo-cd to v10.20.12 ([1114295](https://github.com/this-is-tobi/ohmlab/commit/11142951e3e1ff56ff19adce5b19cf2fd07bfef6))
* **deps:** update helm release coder to v2.40.2 ([d7a6f89](https://github.com/this-is-tobi/ohmlab/commit/d7a6f89e6e642315f2dae9595bc904d1af7db19f))
* **deps:** update kube-prometheus-stack docker tag to v96.3.0 ([7fee22e](https://github.com/this-is-tobi/ohmlab/commit/7fee22e6b0ea92714eb1743f0182a42ce8e7d382))
* **traefik:** update the crowdsec bouncer plugin to v1.8.4 ([5e69e6d](https://github.com/this-is-tobi/ohmlab/commit/5e69e6d2e14d04c9460972c85ec8949bc71698bb))

## [0.26.1](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.26.0...catalog-v0.26.1) (2026-12-15)


### Bug Fixes

* **deps:** update cnpg postgres images ([5d4f780](https://github.com/this-is-tobi/ohmlab/commit/5d4f780aa933ce05ef0ad7276e8fdc2b12801e2f))
* **deps:** update etcd docker tag to v0.9.3 ([4f641f1](https://github.com/this-is-tobi/ohmlab/commit/4f641f1b1d548c6baf8228256446670de0279fb3))
* **deps:** update helm release alloy to v1.17.0 ([4ad32d8](https://github.com/this-is-tobi/ohmlab/commit/4ad32d8273d3b68622e2a0d22c35c7609ea41daf))
* **deps:** update helm release argo-workflows to v2.0.22 ([ca741d7](https://github.com/this-is-tobi/ohmlab/commit/ca741d7f20ee9f5bdc47fbf31f12e09debe0aa4d))
* **deps:** update helm release loki to v22.1.1 ([ef50ed6](https://github.com/this-is-tobi/ohmlab/commit/ef50ed6ca575ebbabfe072ed6369c7037e816eef))
* **deps:** update helm release longhorn to v1.13.1 ([c721e98](https://github.com/this-is-tobi/ohmlab/commit/c721e984941d127e9497a4e8ce612ceb39695c0f))
* **deps:** update helm release traefik to v43.3.0 ([08e2949](https://github.com/this-is-tobi/ohmlab/commit/08e2949c949028696f490c2383b65043aac89930))
* **deps:** update keycloak docker tag to v0.24.2 ([e3a3727](https://github.com/this-is-tobi/ohmlab/commit/e3a372794d86833a645d92c3b764f8e473fa96ae))
* **deps:** update kube-prometheus-stack docker tag to v96.2.2 ([0f51bfd](https://github.com/this-is-tobi/ohmlab/commit/0f51bfd06c533ae41b91dd2d29b0975b8584c4f8))
* **deps:** update valkey docker tag to v0.26.4 ([0f2a541](https://github.com/this-is-tobi/ohmlab/commit/0f2a541e53a13a81e059c37fbcb3217b38398da9))
* **deps:** update valkey docker tag to v0.27.0 ([cd43a0b](https://github.com/this-is-tobi/ohmlab/commit/cd43a0bcec4c0ea9321554ae01d679cbcd257125))

## [0.26.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.25.0...catalog-v0.26.0) (2026-12-12)


### Features

* **deps:** update kube-prometheus-stack docker tag to v96 ([c2d507d](https://github.com/this-is-tobi/ohmlab/commit/c2d507d0a991762bf335e0c8542f79d806f675d1))


### Bug Fixes

* **traefik:** attach the 421 route only to the listeners that cover the host ([423fe92](https://github.com/this-is-tobi/ohmlab/commit/423fe925d7acb5dd45bc951d7190d35b9653cc2d))

## [0.25.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.24.6...catalog-v0.25.0) (2026-12-12)


### Features

* **deps:** update helm release loki to v22 ([a32396e](https://github.com/this-is-tobi/ohmlab/commit/a32396ecbf16ca0e3f61c0efe4f2efe63a022e20))
* **traefik:** publish services outside the cluster and the dashboard ([821c583](https://github.com/this-is-tobi/ohmlab/commit/821c583bc4b4b98db9332097ae4c0532e12093a0))


### Bug Fixes

* **traefik:** answer 421 for the hosts of a tls passthrough listener ([62f15d8](https://github.com/this-is-tobi/ohmlab/commit/62f15d8d2d0b791f554644057a190752fec97288))
* **traefik:** give tls passthrough listeners an entrypoint of their own ([f0cfd4e](https://github.com/this-is-tobi/ohmlab/commit/f0cfd4edf82e4d87ae006163de27ca989ba98032))
* **traefik:** reach external services through the file provider ([dccc6bb](https://github.com/this-is-tobi/ohmlab/commit/dccc6bb93eee5d57d8f30ff8033a502c63f96daf))

## [0.24.6](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.24.5...catalog-v0.24.6) (2026-12-11)


### Bug Fixes

* **deps:** update docker.io/rclone/rclone docker tag to v1.76.1 ([9175be4](https://github.com/this-is-tobi/ohmlab/commit/9175be4e967b1f7205bd6096bc2df56775f82a99))
* **deps:** update ghcr.io/actions/actions-runner docker tag to v2.339.0 ([9574fac](https://github.com/this-is-tobi/ohmlab/commit/9574fac23812be21a75f5a88b4381fb82e694ddf))
* **deps:** update ghcr.io/this-is-tobi/ohmlab/controller docker tag to v0.11.5 ([d2d361d](https://github.com/this-is-tobi/ohmlab/commit/d2d361dc2e409c51ffd2ee566cd6fce8d5d0cef3))
* **deps:** update helm release alloy to v1.16.1 ([67e1ae0](https://github.com/this-is-tobi/ohmlab/commit/67e1ae0c35292785b2a8c8e3382d996dc3ac6990))
* **deps:** update helm release argo-cd to v10.20.9 ([a5e9029](https://github.com/this-is-tobi/ohmlab/commit/a5e90292c036637ff077ac935459da58ee7b1122))
* **deps:** update helm release cloudnative-pg to v0.30.0 ([9702a02](https://github.com/this-is-tobi/ohmlab/commit/9702a02b799246f62a207e810e47dd521735e691))
* **deps:** update helm release harbor to v1.20.0 ([c68cde4](https://github.com/this-is-tobi/ohmlab/commit/c68cde44097f67444f4dd3b3078ed09230ae7f0a))
* **deps:** update helm release loki to v21.6.7 ([5abe14a](https://github.com/this-is-tobi/ohmlab/commit/5abe14ab914db8dda801102acc38c1e95b850d7a))
* **deps:** update helm release traefik to v43.2.0 ([f669ef6](https://github.com/this-is-tobi/ohmlab/commit/f669ef69dfaf60aa8b6238664aacd57955598821))
* **deps:** update keycloak docker tag to v0.24.0 ([a8781b5](https://github.com/this-is-tobi/ohmlab/commit/a8781b5fdb2a09646ca2c209e98618487960e95a))
* **deps:** update kube-prometheus-stack docker tag to v94.7.1 ([289a0d1](https://github.com/this-is-tobi/ohmlab/commit/289a0d18ea22454702449490d14d6f7b841318c2))
* **deps:** update valkey docker tag to v0.26.3 ([5379892](https://github.com/this-is-tobi/ohmlab/commit/5379892fb02137457b2908893f0adef2bd5e4ee1))

## [0.24.5](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.24.4...catalog-v0.24.5) (2026-12-09)


### Bug Fixes

* **deps:** update backup-utils docker tag to v2.6.4 ([918a07e](https://github.com/this-is-tobi/ohmlab/commit/918a07e21c3a12836cb9f507f53d81c30b89ca3a))
* **deps:** update cnpg postgres images ([17f96a9](https://github.com/this-is-tobi/ohmlab/commit/17f96a9bb6e8ddb75d60bd42e0cb98c9ff132a84))
* **deps:** update ghcr.io/this-is-tobi/ohmlab/controller docker tag to v0.11.4 ([4056f3a](https://github.com/this-is-tobi/ohmlab/commit/4056f3a8b4c4faf46ae8b9b38b245ce371869628))
* **deps:** update helm release argo-workflows to v2.0.21 ([91c8da3](https://github.com/this-is-tobi/ohmlab/commit/91c8da3234f36bd1f741801a6526675fa8771c27))
* **deps:** update helm release coder to v2.40.1 ([5705324](https://github.com/this-is-tobi/ohmlab/commit/57053247b12d3a6887302642b0ca3af7a3d4609e))
* **deps:** update helm release harbor to v1.19.5 ([a7bed98](https://github.com/this-is-tobi/ohmlab/commit/a7bed98b0b5b50d3b3e7943f8c6b3d836aa0e1f9))
* **deps:** update helm release teleport-cluster to v19.0.3 ([bef0a71](https://github.com/this-is-tobi/ohmlab/commit/bef0a71541747c9f8ff8be832e3beb3e6df446c9))
* **deps:** update helm release trivy-operator to v0.39.0 ([1288f4b](https://github.com/this-is-tobi/ohmlab/commit/1288f4b8684c6875dec527346a97c6cd896df5a6))

## [0.24.4](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.24.3...catalog-v0.24.4) (2026-12-05)


### Bug Fixes

* **deps:** update backup-utils docker tag to v2.6.3 ([44f614e](https://github.com/this-is-tobi/ohmlab/commit/44f614ea5d3caa3d16d6352971bd22dafee99aa8))
* **deps:** update helm release loki to v21.6.6 ([e0225e4](https://github.com/this-is-tobi/ohmlab/commit/e0225e413c6879b35cdaa5b28469af4bb7e234a1))
* **deps:** update helm release traefik to v43.1.0 ([b579f16](https://github.com/this-is-tobi/ohmlab/commit/b579f16b418a6f8cfbd206528dad060606713ae6))
* **deps:** update homepage docker tag to v0.4.0 ([1783b91](https://github.com/this-is-tobi/ohmlab/commit/1783b91933d516a2b059b2511da67ed08374a446))
* **deps:** update system-upgrade-controller docker tag to v0.1.2 ([5159f7c](https://github.com/this-is-tobi/ohmlab/commit/5159f7c2b5f6c8cc016a280066b00567cecf6318))
* **deps:** update vso-utils docker tag to v2.4.1 ([19db868](https://github.com/this-is-tobi/ohmlab/commit/19db86833af159c7f60efffd62413e87de49ebff))

## [0.24.3](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.24.2...catalog-v0.24.3) (2026-12-04)


### Bug Fixes

* **deps:** update ghcr.io/this-is-tobi/ohmlab/controller docker tag to v0.11.3 ([fb14725](https://github.com/this-is-tobi/ohmlab/commit/fb147254fd835d9e43b9f110d6dd01d1cd2e0db1))
* **deps:** update helm release argo-cd to v10.20.4 ([ee4152b](https://github.com/this-is-tobi/ohmlab/commit/ee4152b43f641d0d0b0d45e9640152e58c4f7f9e))
* **deps:** update helm release loki to v21.6.5 ([06c4785](https://github.com/this-is-tobi/ohmlab/commit/06c478552a9412f40f15c537300ca1483b3127b9))
* **deps:** update helm release traefik to v43.0.1 ([a7bf3cc](https://github.com/this-is-tobi/ohmlab/commit/a7bf3cc9fe7b5eb7106c0af11ec99cfbab5215c5))
* **deps:** update keycloak docker tag to v0.23.0 ([5b41557](https://github.com/this-is-tobi/ohmlab/commit/5b415572640a7f702294032f8319a456ae57e652))
* **deps:** update kube-prometheus-stack docker tag to v94.4.1 ([0252df5](https://github.com/this-is-tobi/ohmlab/commit/0252df514b6c33c059ac1fa8b12e2a6906ac2be3))
* **deps:** update kube-prometheus-stack docker tag to v94.4.2 ([5687069](https://github.com/this-is-tobi/ohmlab/commit/568706973f5dc62bde3d02991b51651bccce046e))
* **deps:** update kube-prometheus-stack docker tag to v94.5.0 ([df53ebb](https://github.com/this-is-tobi/ohmlab/commit/df53ebbf3fa773e0e7a8824e4421d9929debdec4))
* **deps:** update valkey docker tag to v0.26.2 ([6899085](https://github.com/this-is-tobi/ohmlab/commit/6899085c55f70e0b9cb8b602f89372e2325a5612))

## [0.24.2](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.24.1...catalog-v0.24.2) (2026-12-01)


### Bug Fixes

* **deps:** update helm release argo-cd to v10.20.2 ([8e178ce](https://github.com/this-is-tobi/ohmlab/commit/8e178ce38c32048e53cdc02ec6876fbf2a150f41))
* **deps:** update helm release argo-workflows to v2.0.20 ([be39c13](https://github.com/this-is-tobi/ohmlab/commit/be39c1352af26df4bfda1ffabeca98bb294038d6))
* **deps:** update helm release coder to v2.40.0 ([b5aa685](https://github.com/this-is-tobi/ohmlab/commit/b5aa685ee28e13fdce1274189a96d5982b85edee))
* **deps:** update helm release mattermost-team-edition to v6.6.113 ([275242c](https://github.com/this-is-tobi/ohmlab/commit/275242cc23321a91e7bdaf2747a917f0b8770348))
* **deps:** update helm release teleport-cluster to v19.0.2 ([1608c2a](https://github.com/this-is-tobi/ohmlab/commit/1608c2a430dfbf0e176c0c0b659c976f96788c54))
* **deps:** update kube-prometheus-stack docker tag to v94.4.0 ([4fa52dc](https://github.com/this-is-tobi/ohmlab/commit/4fa52dccae3a78d0bcc080471d4dcf6fe0aba3a0))

## [0.24.1](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.24.0...catalog-v0.24.1) (2026-11-30)


### Bug Fixes

* **deps:** update cnpg postgres images ([686c5a2](https://github.com/this-is-tobi/ohmlab/commit/686c5a24411cc24bda1bb87fe69ebf1059caba13))
* **deps:** update helm release vault to v0.35.0 ([0304262](https://github.com/this-is-tobi/ohmlab/commit/0304262e0253f9dd37966a0712e6ec147ea308bf))
* **deps:** update kube-prometheus-stack docker tag to v94.3.0 ([37ce419](https://github.com/this-is-tobi/ohmlab/commit/37ce419107ff5b95cd06c6edf8c306ef531fe733))

## [0.24.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.23.2...catalog-v0.24.0) (2026-11-28)


### Features

* **deps:** update helm release apisix to v3 ([515d483](https://github.com/this-is-tobi/ohmlab/commit/515d48377326bc28989b44f89608124c61c39bda))
* **deps:** update helm release teleport-cluster to v19 ([8233f74](https://github.com/this-is-tobi/ohmlab/commit/8233f7465dc43c4d96aafb6fb26cefa81e8b52a1))
* **deps:** update helm release traefik to v43 ([974a2db](https://github.com/this-is-tobi/ohmlab/commit/974a2dbf3df644b1dfe17a3be56f6654d86f1556))
* **deps:** update kube-prometheus-stack docker tag to v94 ([c8fefe4](https://github.com/this-is-tobi/ohmlab/commit/c8fefe4d6433a048bc7293ec905fc34ca2e67769))


### Bug Fixes

* **apisix:** let the chart create the gatewayproxy ([8489d21](https://github.com/this-is-tobi/ohmlab/commit/8489d212cc8198de503214e57945be447e986fb6))
* **deps:** update helm release loki to v21.6.4 ([b8f84b1](https://github.com/this-is-tobi/ohmlab/commit/b8f84b1f8ba93030573d09d9496a287387025f5d))

## [0.23.2](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.23.1...catalog-v0.23.2) (2026-11-28)


### Bug Fixes

* **deps:** update ghcr.io/this-is-tobi/ohmlab/controller docker tag to v0.11.2 ([6084294](https://github.com/this-is-tobi/ohmlab/commit/6084294fa8c71420ebafa433aa1390f763775d92))
* **deps:** update helm release argo-cd to v10.20.0 ([19eb00e](https://github.com/this-is-tobi/ohmlab/commit/19eb00ecb3f45821ab82372ccfe3befe6a63fad1))
* **deps:** update helm release argo-workflows to v2.0.19 ([c1a204d](https://github.com/this-is-tobi/ohmlab/commit/c1a204db576f365d9bd2311046f37c051e241fee))
* **deps:** update helm release coder to v2.39.5 ([5b4e7ec](https://github.com/this-is-tobi/ohmlab/commit/5b4e7ec5a903aba404b5399caee4739c7479a768))
* **deps:** update helm release loki to v21.6.3 ([b64d4b2](https://github.com/this-is-tobi/ohmlab/commit/b64d4b29697cec323c80b81b7992680be98e3f72))
* **deps:** update helm release rustfs to v1.0.7 ([84593e0](https://github.com/this-is-tobi/ohmlab/commit/84593e0bdfcd05ad6150f0f058d69c6e5a372db1))
* **deps:** update helm release traefik to v42.4.3 ([8d96d73](https://github.com/this-is-tobi/ohmlab/commit/8d96d73ee2a666de63a265d036b2b57a948e43d6))
* **deps:** update kube-prometheus-stack docker tag to v93.11.1 ([5a5b072](https://github.com/this-is-tobi/ohmlab/commit/5a5b072830926fe3530e5b9a65a67a72bbc3b36f))
* **deps:** update sonarqube ([5e0d24a](https://github.com/this-is-tobi/ohmlab/commit/5e0d24a5b07beafef2a2f5632a4e10beff7b5452))

## [0.23.1](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.23.0...catalog-v0.23.1) (2026-11-23)


### Bug Fixes

* **deps:** update cnpg postgres images ([832715e](https://github.com/this-is-tobi/ohmlab/commit/832715e2aa38c75ac6d2365b82a7c9187443066d))
* **deps:** update etcd docker tag to v0.9.2 ([fbbacf6](https://github.com/this-is-tobi/ohmlab/commit/fbbacf645b7a47f51fc38176851e4f5de06e0120))
* **deps:** update helm release loki to v21.5.0 ([0d78497](https://github.com/this-is-tobi/ohmlab/commit/0d784978f25c249f6aeab6927b57889304647647))
* **deps:** update helm release sops-secrets-operator to v0.30.2 ([0aa9f39](https://github.com/this-is-tobi/ohmlab/commit/0aa9f39d99ecbfc8fdfbd9b8dd51c2b8b8a0f211))
* **deps:** update helm release traefik to v42.4.2 ([f6f756c](https://github.com/this-is-tobi/ohmlab/commit/f6f756c9b0af4f800cd03482493399e8e1def409))
* **deps:** update kube-prometheus-stack docker tag to v93.9.0 ([0ad2ab2](https://github.com/this-is-tobi/ohmlab/commit/0ad2ab2d03b843bd12155623beb7c99fa4082ab5))

## [0.23.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.22.1...catalog-v0.23.0) (2026-11-21)


### Features

* **controller:** name a store's replicator record ([cff9eb9](https://github.com/this-is-tobi/ohmlab/commit/cff9eb95f68a3286c1d1268f800a1801dbaa4bc6))
* **rustfs:** copy a store's buckets to an encrypted cloud replica ([cefeada](https://github.com/this-is-tobi/ohmlab/commit/cefeadab8e8bff5f36c869622424ebf1ce606cbb))
* **storage:** wire a store's cloud replica from instance.yaml ([4006e3c](https://github.com/this-is-tobi/ohmlab/commit/4006e3c1499e6680941f2d041f48cb33e7e56f4e))


### Bug Fixes

* **deps:** update cnpg postgres images ([3061eec](https://github.com/this-is-tobi/ohmlab/commit/3061eec1c8630f1e56436805244ed1cffa66b2fd))
* **deps:** update ghcr.io/this-is-tobi/ohmlab/controller docker tag to v0.11.1 ([f364436](https://github.com/this-is-tobi/ohmlab/commit/f36443627081ce84a1472422e664c16891a3cc07))
* **deps:** update helm release loki to v21.4.2 ([733744d](https://github.com/this-is-tobi/ohmlab/commit/733744dd420048548f4cd3f0544ab76f66b75c2e))
* **deps:** update helm release loki to v21.4.3 ([e21039d](https://github.com/this-is-tobi/ohmlab/commit/e21039d68e61dd3211e289a8b723e3ae4bef587b))
* **deps:** update helm release teleport-cluster to v18.11.13 ([22f70d5](https://github.com/this-is-tobi/ohmlab/commit/22f70d573101c14382d01d914621ceba1e3961c3))
* **deps:** update kube-prometheus-stack docker tag to v93.6.0 ([b28ca6e](https://github.com/this-is-tobi/ohmlab/commit/b28ca6efc442e54097532d79f3f1450b05a3e301))
* **deps:** update kube-prometheus-stack docker tag to v93.6.1 ([4863b64](https://github.com/this-is-tobi/ohmlab/commit/4863b64a63d3c6fb6175236ee9dbb4863dcb3ba5))
* **deps:** update valkey docker tag to v0.26.1 ([12e3b95](https://github.com/this-is-tobi/ohmlab/commit/12e3b95c177bf5a13f62a71d9c53da3e4eaf0d98))
* **rustfs:** never let a refilled store shrink its replica ([971446d](https://github.com/this-is-tobi/ohmlab/commit/971446d54a4efd81b84962cb4d6cdd755b602d84))

## [0.22.1](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.22.0...catalog-v0.22.1) (2026-11-19)


### Bug Fixes

* **deps:** update helm release argo-cd to v10.18.1 ([45ba3c9](https://github.com/this-is-tobi/ohmlab/commit/45ba3c9770e91dff0114b3bdc7d1db976d4442ff))
* **deps:** update helm release argo-cd to v10.18.2 ([bb1593f](https://github.com/this-is-tobi/ohmlab/commit/bb1593f95fe4b415027eabed9837266c4a9b041f))
* **deps:** update helm release coder to v2.39.4 ([8654611](https://github.com/this-is-tobi/ohmlab/commit/8654611ff940b63afaeaf327ff74cbc64206c47f))
* **deps:** update helm release mattermost-team-edition to v6.6.112 ([23ca260](https://github.com/this-is-tobi/ohmlab/commit/23ca260e798685d021f9efd1670fd53e2f9b19ed))
* **deps:** update helm release sops-secrets-operator to v0.30.1 ([65b3c7d](https://github.com/this-is-tobi/ohmlab/commit/65b3c7d3e0b36e8806963147a878443d58605509))
* **deps:** update helm release teleport-cluster to v18.11.12 ([bd88993](https://github.com/this-is-tobi/ohmlab/commit/bd8899306472e4d9ab2fcfb9dce99d48fdc447ff))
* **deps:** update helm release traefik to v42.4.1 ([f93958d](https://github.com/this-is-tobi/ohmlab/commit/f93958dbfdc8bf973782726b2fafcb28aef33042))
* **deps:** update keycloak docker tag to v0.22.4 ([9a4ed60](https://github.com/this-is-tobi/ohmlab/commit/9a4ed601e24a3515590171fed3a3ce717b153b85))
* **deps:** update kube-prometheus-stack docker tag to v93.4.1 ([e0564f9](https://github.com/this-is-tobi/ohmlab/commit/e0564f9b9ee05870018b5e0d1e4578719fb61e4c))

## [0.22.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.21.1...catalog-v0.22.0) (2026-11-18)


### Features

* **deps:** update kube-prometheus-stack docker tag to v93 ([d71a62c](https://github.com/this-is-tobi/ohmlab/commit/d71a62cf19b93d0b23d512a3cd3c43dc940c77b9))


### Bug Fixes

* **deps:** update cnpg postgres images ([4cc165e](https://github.com/this-is-tobi/ohmlab/commit/4cc165ea34261c3e6e363c559edfdf28bfb18885))
* **deps:** update etcd docker tag to v0.9.1 ([dbcad39](https://github.com/this-is-tobi/ohmlab/commit/dbcad39f2c4c144c2b83864d63849886af81d083))
* **deps:** update ghcr.io/this-is-tobi/mirror/outline docker tag to v1.13.0 ([0a1a9cc](https://github.com/this-is-tobi/ohmlab/commit/0a1a9cc7aaf7969cf29c075b90da34d5592df8eb))
* **deps:** update helm release cilium to v1.20.5 ([1d73853](https://github.com/this-is-tobi/ohmlab/commit/1d73853a935b1525ac6b4b5a964c5432682c778d))
* **deps:** update helm release cloudnative-pg to v0.29.2 ([e5b4cd7](https://github.com/this-is-tobi/ohmlab/commit/e5b4cd703e06a576b9778e271cebc90204a3c1b0))
* **deps:** update helm release rustfs to v1.0.6 ([f626ae4](https://github.com/this-is-tobi/ohmlab/commit/f626ae4f4c9bd760e3161eba5410d15b23e44162))

## [0.21.1](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.21.0...catalog-v0.21.1) (2026-11-14)


### Bug Fixes

* **cnpg:** give the barman-cloud sidecar requests and limits ([dc7d7c8](https://github.com/this-is-tobi/ohmlab/commit/dc7d7c821e6a8d208e534216231b65e6f77e9dac))
* **cnpg:** take the base backups on the primary ([5cb2e52](https://github.com/this-is-tobi/ohmlab/commit/5cb2e52b2a0fc343d8c3e23df3573b1fc2ccd250))
* **deps:** update backup-utils docker tag to v2.6.1 ([7fb6e5a](https://github.com/this-is-tobi/ohmlab/commit/7fb6e5a59607a053bf1f2b59b785e096135c2d6d))
* **deps:** update helm release alloy to v1.16.0 ([cdafe92](https://github.com/this-is-tobi/ohmlab/commit/cdafe9295dde5a97fb17010cf0fef81ce63aae2c))
* **deps:** update helm release apisix to v2.19.0 ([5889cee](https://github.com/this-is-tobi/ohmlab/commit/5889cee877eef6803f1dff12beec54ae5ddf68e2))
* **deps:** update homepage docker tag to v0.3.0 ([2855455](https://github.com/this-is-tobi/ohmlab/commit/2855455dbcbc4151f49ad0118b9ed365d45132e0))
* **ohmlab-controller:** ask the store's v3 admin API at once ([38bc14c](https://github.com/this-is-tobi/ohmlab/commit/38bc14c1dba60f4e5fe05ddfd83e61ce4deb634c))
* **rustfs:** make a store wait for the instance-manager's wiring ([77b12ef](https://github.com/this-is-tobi/ohmlab/commit/77b12ef882293808d568465f77bf966c9a930262))
* **storage:** leave out the egress policy of a claim whose namespace keeps egress open ([8827119](https://github.com/this-is-tobi/ohmlab/commit/8827119c4286a6a46197d4b9878426fcea39bfea))
* **vault-operator:** address the store's buckets by path in the snapshot job ([2074b34](https://github.com/this-is-tobi/ohmlab/commit/2074b348a8cb4dc3c84212cfb071087eeb199b82))

## [0.21.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.20.0...catalog-v0.21.0) (2026-11-13)


### Features

* **catalog:** back up Postgres to the app's storage claim ([a58ae21](https://github.com/this-is-tobi/ohmlab/commit/a58ae216e33089aca31041a15b2d7c319c9dceba))
* **instance-manager:** a storage registry that wires each app to its claims ([669199b](https://github.com/this-is-tobi/ohmlab/commit/669199b827a429b03a877f9eefb0c75d9569324f))
* **ohmlab-controller:** alert on stale Postgres and Vault backups ([46b69f7](https://github.com/this-is-tobi/ohmlab/commit/46b69f7ec00e54d70dab6e61dbacbf961da230e7))
* **storage-claims:** render the claims of a tier's enabled apps ([6a94c63](https://github.com/this-is-tobi/ohmlab/commit/6a94c6348460b89934fb30b7018eb37989ba7714))
* **vault-operator:** set up Vault for the storage target and the snapshot job ([63dbb20](https://github.com/this-is-tobi/ohmlab/commit/63dbb20dace69511d90a06340d341f409b0d0114))


### Bug Fixes

* **deps:** backup-utils 2.6.0 ([69ef6af](https://github.com/this-is-tobi/ohmlab/commit/69ef6afdb1866e4444aede5f44ad50eca06480f6))
* **deps:** update cnpg postgres images ([8dfb16b](https://github.com/this-is-tobi/ohmlab/commit/8dfb16bb5f852eeea968c28ba633663c57de033f))
* **deps:** update ghcr.io/this-is-tobi/ohmlab/controller docker tag to v0.10.0 ([3ff34e2](https://github.com/this-is-tobi/ohmlab/commit/3ff34e2b6965a11d1857037610a1bd6d9188a321))
* **deps:** update ghcr.io/this-is-tobi/ohmlab/controller docker tag to v0.9.0 ([2c0debf](https://github.com/this-is-tobi/ohmlab/commit/2c0debf71a42789bb6dfd7e035f2da3629c82898))
* **deps:** update helm release loki to v21.2.3 ([1d0bb59](https://github.com/this-is-tobi/ohmlab/commit/1d0bb592f3c2c59313555370491c17f982a70305))
* **deps:** update helm release sops-secrets-operator to v0.30.0 ([ba4718e](https://github.com/this-is-tobi/ohmlab/commit/ba4718e196f9c022857749ed8419212b3d3d3d8e))
* **deps:** update helm release traefik to v42.4.0 ([4dffb9c](https://github.com/this-is-tobi/ohmlab/commit/4dffb9c0bae01900c92f69a596bfc555af38b5e3))
* **storage:** close the final review's findings before rollout ([27c8bf7](https://github.com/this-is-tobi/ohmlab/commit/27c8bf753c17f0c0b444193d679d76dfa15e9c90))

## [0.20.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.19.3...catalog-v0.20.0) (2026-11-12)


### Features

* **api:** the S3Bucket kind ([b9fa668](https://github.com/this-is-tobi/ohmlab/commit/b9fa6683c25a6a85731716fe7a15c1f455a34ff9))
* **ohmlab-controller:** package the storage target ([180656e](https://github.com/this-is-tobi/ohmlab/commit/180656e701c13f69b16774a52fc119cb9036788c))


### Bug Fixes

* **controller:** keep a rotated key's grace when Vault fails between two writes ([ce788c0](https://github.com/this-is-tobi/ohmlab/commit/ce788c0ed943808c39b87867b95cbed8b4925d9f))
* **deps:** update dependency hashicorp/vault to v2.2.2 ([dfecb50](https://github.com/this-is-tobi/ohmlab/commit/dfecb50c9b5cf7b0f1c0a008266e3737702f9e8b))
* **deps:** update valkey docker tag to v0.26.0 ([a8d7084](https://github.com/this-is-tobi/ohmlab/commit/a8d7084a22729c0c1913f39ff67bbc4189e1bb55))
* **ohmlab-controller:** give the storage target the memory its key derivations need ([3755aa5](https://github.com/this-is-tobi/ohmlab/commit/3755aa53fa016947b8036e2972c733f6864d6277))

## [0.19.3](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.19.2...catalog-v0.19.3) (2026-11-11)


### Bug Fixes

* **deps:** update helm release argo-cd to v10.18.0 ([12c9d28](https://github.com/this-is-tobi/ohmlab/commit/12c9d2800bd43144b7cdafce51f95570a6de01a0))
* **deps:** update helm release kyverno to v3.10.0 ([76ae084](https://github.com/this-is-tobi/ohmlab/commit/76ae084e08802a8a54f3ac53c446359ffd7e3762))
* **deps:** update helm release loki to v21.2.1 ([e4dd3ce](https://github.com/this-is-tobi/ohmlab/commit/e4dd3ce33f9a0a91dc8c97372106504bffb245f2))
* **deps:** update helm release plugin-barman-cloud to v0.9.0 ([241947a](https://github.com/this-is-tobi/ohmlab/commit/241947a9e8643015c4cd73497aa9531a59fa4b9c))

## [0.19.2](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.19.1...catalog-v0.19.2) (2026-11-11)


### Bug Fixes

* **deps:** update backup-utils docker tag to v2.5.9 ([64217ec](https://github.com/this-is-tobi/ohmlab/commit/64217ec06f2777c11428cf427865ec4c642d5c22))
* **deps:** update cnpg postgres images ([3e33584](https://github.com/this-is-tobi/ohmlab/commit/3e33584cbc69c0dd6c63c614829c1b2999cdf44d))
* **deps:** update helm release apisix to v2.18.3 ([14db171](https://github.com/this-is-tobi/ohmlab/commit/14db1719e21e209e9bf8219a45de823baffefae5))
* **deps:** update helm release argo-cd to v10.17.1 ([a00a438](https://github.com/this-is-tobi/ohmlab/commit/a00a438e853cb21dd74bfea2c56f3ba8893083cd))
* **deps:** update helm release argo-cd to v10.17.2 ([ad8da1f](https://github.com/this-is-tobi/ohmlab/commit/ad8da1fcb52b7acbf7572839a7da601a92731573))
* **deps:** update helm release coder to v2.39.1 ([da5deb5](https://github.com/this-is-tobi/ohmlab/commit/da5deb59076f35d883e654693b836107b2726b93))
* **deps:** update helm release oauth2-proxy to v10.7.3 ([6d396c9](https://github.com/this-is-tobi/ohmlab/commit/6d396c91981e629d8058b78d8e84fc476ea0558f))
* **deps:** update helm release oauth2-proxy to v10.7.4 ([c4dac56](https://github.com/this-is-tobi/ohmlab/commit/c4dac567c2186815196246b8ef54e0919574f8d2))
* **deps:** update helm release rustfs to v1.0.5 ([0b24889](https://github.com/this-is-tobi/ohmlab/commit/0b24889344f0f2e7cde788a6945070285fcd2e14))
* **deps:** update helm release sops-secrets-operator to v0.29.2 ([15fc44d](https://github.com/this-is-tobi/ohmlab/commit/15fc44debffb720cba5e44c77f054b6f12d4bc36))
* **deps:** update helm release sops-secrets-operator to v0.29.3 ([25b3e40](https://github.com/this-is-tobi/ohmlab/commit/25b3e40d0756f01e1d5d04e11ab71d9e95f27991))
* **deps:** update helm release teleport-cluster to v18.11.10 ([43b9f04](https://github.com/this-is-tobi/ohmlab/commit/43b9f04115109ffb1e9c0d491e32b03975be3a14))
* **deps:** update helm release traefik to v42.3.2 ([e689a79](https://github.com/this-is-tobi/ohmlab/commit/e689a79a59df09812f08d802fab8db3d809adc27))

## [0.19.1](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.19.0...catalog-v0.19.1) (2026-11-09)


### Bug Fixes

* **deps:** update ghcr.io/this-is-tobi/ohmlab/controller docker tag to v0.8.0 ([2e69768](https://github.com/this-is-tobi/ohmlab/commit/2e697686fd0d1a7b199e72f6c92e8a67d1432484))

## [0.19.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.18.0...catalog-v0.19.0) (2026-11-08)


### Features

* **argo-cd:** serve the tenant Argo CD's Redis over TLS by default ([df0bfb6](https://github.com/this-is-tobi/ohmlab/commit/df0bfb64e8bac7bca28b2b4c66a5162e0896eb74))
* **argo-cd:** serve the tenant Argo CD's Redis over TLS, as an option ([4d136b5](https://github.com/this-is-tobi/ohmlab/commit/4d136b5dc5bd11e075182483a8b6820e67bf683b))
* **cilium,longhorn:** serve the oauth2-proxies over TLS from the internal CA ([245490f](https://github.com/this-is-tobi/ohmlab/commit/245490ff9f0de7dc35cd7e7b880b977d7ede97d9))
* **gitea:** serve Gitea over TLS from the internal CA ([6f69d34](https://github.com/this-is-tobi/ohmlab/commit/6f69d34e361a2101804d293d9ee2b9a27e1e96b3))
* **keycloak:** serve Keycloak over TLS from the internal CA, as an option ([f7fc0ba](https://github.com/this-is-tobi/ohmlab/commit/f7fc0ba1b2ab8d096709510be4d4f9da82e54fa8))
* **mattermost:** cap the ephemeral storage of its emptyDir volumes ([7431cb4](https://github.com/this-is-tobi/ohmlab/commit/7431cb4596ff68ca38a4064884a1de71b15631ba))
* **ohmlab-controller:** keep the certificates target's patches to its annotation ([5bc1308](https://github.com/this-is-tobi/ohmlab/commit/5bc130860a27b5870846fbac3b9965471562a69d))
* **ohmlab-controller:** package the certificates target ([c9fb2c3](https://github.com/this-is-tobi/ohmlab/commit/c9fb2c31b2b72bdb8e398199eb16a8d06b213425))
* **prometheus-stack:** serve Grafana over TLS from the internal CA ([192442e](https://github.com/this-is-tobi/ohmlab/commit/192442e15480d787f7fe45ad1773272a9d2b426a))
* **rustfs:** serve RustFS over TLS from the internal CA ([1d56e69](https://github.com/this-is-tobi/ohmlab/commit/1d56e6918159c17004624c28c4588a89008e91ad))
* **trust-manager:** publish each CA only where the instance lists it ([c594d4e](https://github.com/this-is-tobi/ohmlab/commit/c594d4ee9c0b3ba2e082d5346cad7a53a84b0956))


### Bug Fixes

* **argo-cd:** mount no service account token in the tenant Redis pod ([0648794](https://github.com/this-is-tobi/ohmlab/commit/0648794d12aa6505835193516f000f27c7178024))
* **argo-cd:** run the Redis exporter its ServiceMonitor scrapes ([27226a6](https://github.com/this-is-tobi/ohmlab/commit/27226a6bc6efcecd93bb6bace8e8a86a8abb622f))
* **argo-cd:** turn off the Redis exporter's /scrape endpoint ([b07679e](https://github.com/this-is-tobi/ohmlab/commit/b07679eb97113b7c493048626c02d49e6bca006e))
* **deps:** update ghcr.io/this-is-tobi/ohmlab/controller docker tag to v0.7.0 ([1a00362](https://github.com/this-is-tobi/ohmlab/commit/1a00362df7e2a50246276427a423eee871e1c317))
* **deps:** update helm release argo-cd to v10.17.0 ([698aa04](https://github.com/this-is-tobi/ohmlab/commit/698aa0441fc890f1c963acb75b74614eaab65e77))
* **keycloak:** accept any https URL for keycloak-config-cli with TLS on ([4588306](https://github.com/this-is-tobi/ohmlab/commit/4588306accf45ad9d98a059506481e291ac09714))
* **keycloak:** add the gateway's policy with the route that uses it ([3ab8e93](https://github.com/this-is-tobi/ohmlab/commit/3ab8e93e1357676cda7b1becb12bd4b32e9bdf00))
* **rustfs:** cover both RustFS ports with one policy targetRef ([8b80f0c](https://github.com/this-is-tobi/ohmlab/commit/8b80f0c1f64a551c9fb0f3ed73047112c3b19745))

## [0.18.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.17.0...catalog-v0.18.0) (2026-11-08)


### Features

* **deps:** update kube-prometheus-stack docker tag to v93 ([eb63cca](https://github.com/this-is-tobi/ohmlab/commit/eb63cca1ce49b0192302ac8616480e3b4dbe062b))


### Bug Fixes

* **deps:** update ghcr.io/this-is-tobi/ohmlab/controller docker tag to v0.6.0 ([720ad46](https://github.com/this-is-tobi/ohmlab/commit/720ad468e3bc9c5f68d02cba6eb105ca4ad31599))
* **deps:** update helm release argo-cd to v10.15.0 ([61dddbf](https://github.com/this-is-tobi/ohmlab/commit/61dddbf8ad1792ed10e0ae184f8336f578fce1da))
* **keycloak:** drop the vault-core callback no flow sends ([45ce904](https://github.com/this-is-tobi/ohmlab/commit/45ce904a4e1ac71ae1a09ce15afaf6b5c47a611f))


### Reverts

* **prometheus-stack:** go back to kube-prometheus-stack 92.22.0 ([ac27521](https://github.com/this-is-tobi/ohmlab/commit/ac2752133ab1fe442b6b51048192d93b39e8e03c))

## [0.17.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.16.0...catalog-v0.17.0) (2026-11-07)


### Features

* **gitea:** issue Valkey's certificate from a chosen issuer ([1839164](https://github.com/this-is-tobi/ohmlab/commit/1839164e2a310c895a5d75da2d21f3556149f17f))
* **gitea:** verify Valkey's certificate ([7eb5bcd](https://github.com/this-is-tobi/ohmlab/commit/7eb5bcd292df5ccb1dbeb509ab064435ce80209b))


### Bug Fixes

* **deps:** update helm release teleport-cluster to v18.11.9 ([8f47eb7](https://github.com/this-is-tobi/ohmlab/commit/8f47eb7adf5fc56a9776f68d65016ca9a09b3c49))
* **deps:** update kube-prometheus-stack docker tag to v92.22.0 ([2dffa97](https://github.com/this-is-tobi/ohmlab/commit/2dffa974a6c157e34f238e27e1d6fe1f7e041d19))
* **gitea:** keep the namespace CA's key when it renews ([7e4dd0a](https://github.com/this-is-tobi/ohmlab/commit/7e4dd0a62be42a1b18d6baf002c9fc0a72920391))
* **gitea:** reload Valkey's certificate when it renews ([da20eca](https://github.com/this-is-tobi/ohmlab/commit/da20ecae4fba63708952c57ac1e273dbe7be712a))
* **keycloak:** allow the callback Gitea signs in with ([8d41e42](https://github.com/this-is-tobi/ohmlab/commit/8d41e4208761960811ae8c8cf666a7828f85ee87))

## [0.16.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.15.0...catalog-v0.16.0) (2026-11-06)


### Features

* **instance-manager:** name the hub to an instance's apps ([05bfe8b](https://github.com/this-is-tobi/ohmlab/commit/05bfe8bb6b007ceb07ba3ff8e1f01e615d764ffb))
* **keycloak:** a remote instance's Keycloak leaves out the system realm ([5527672](https://github.com/this-is-tobi/ohmlab/commit/552767286ece32aba0e21cf96c3cf35d84918078))


### Bug Fixes

* **deps:** update dependency cnescatlab/sonar-cnes-report to v5.0.5 ([70f2943](https://github.com/this-is-tobi/ohmlab/commit/70f29438cda47d3a8fc2efd3406a71ee91f7aa72))
* **deps:** update ghcr.io/this-is-tobi/ohmlab/controller docker tag to v0.5.1 ([57d2501](https://github.com/this-is-tobi/ohmlab/commit/57d25012378b552222150d41e3383ce1bf36b662))
* **deps:** update helm release argo-workflows to v2.0.18 ([db87760](https://github.com/this-is-tobi/ohmlab/commit/db87760f28b79aa80a93f7da4426cf417b067462))
* **deps:** update helm release traefik to v42.3.1 ([9f6f7d5](https://github.com/this-is-tobi/ohmlab/commit/9f6f7d5ba99d749c36d59dc41ab584ddd247cc83))
* **deps:** update kube-prometheus-stack docker tag to v92.21.2 ([c1f2e66](https://github.com/this-is-tobi/ohmlab/commit/c1f2e66bb03469424efd1d0cc18ff3f2bbda5732))
* **deps:** update vso-utils docker tag to v2.4.0 ([18cec5b](https://github.com/this-is-tobi/ohmlab/commit/18cec5ba55d13a8780ce64c159ba5098f0f9be8a))
* **traefik:** set the Service type where the chart reads it ([f388e2b](https://github.com/this-is-tobi/ohmlab/commit/f388e2bd8f086e2e7dfb94bc759721bbea534538))

## [0.15.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.14.0...catalog-v0.15.0) (2026-11-06)


### Features

* **kyverno:** let a built-in exception cover more namespaces ([680e86c](https://github.com/this-is-tobi/ohmlab/commit/680e86c291440c3e3bf64995f4a2bf0eba69c039))


### Bug Fixes

* **deps:** update helm release argo-cd to v10.14.0 ([c0fdb49](https://github.com/this-is-tobi/ohmlab/commit/c0fdb491937032c28731cb52fe0aa13401b3829c))
* **deps:** update helm release crowdsec to v0.24.3 ([a0ed912](https://github.com/this-is-tobi/ohmlab/commit/a0ed9120fb3cb09d3a7a834031d92b9198ded5a0))
* **deps:** update helm release mattermost-team-edition to v6.6.111 ([9b185ed](https://github.com/this-is-tobi/ohmlab/commit/9b185ed36be2acbf538975e35924ddbbf9b1c697))
* **deps:** update helm release oauth2-proxy to v10.7.2 ([b47d6c8](https://github.com/this-is-tobi/ohmlab/commit/b47d6c8a6761a66751232502d12301cc632a80e9))
* **deps:** update kube-prometheus-stack docker tag to v92.21.1 ([958be8a](https://github.com/this-is-tobi/ohmlab/commit/958be8a6282b6a41823f091a5e41e22724bd7421))
* **prometheus-stack:** render Grafana's database only with Grafana ([a956e39](https://github.com/this-is-tobi/ohmlab/commit/a956e39474e66e524b61e393dba705c7d53d9059))
* **vault-operator:** a spoke instance's seeds keep its mount in their names ([0cfe3fd](https://github.com/this-is-tobi/ohmlab/commit/0cfe3fd88a481dff386e157f48d6a1955a47acd7))

## [0.14.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.13.1...catalog-v0.14.0) (2026-11-05)


### ⚠ BREAKING CHANGES

* **vault-operator:** spoke clusters declare their instances

### Features

* **charts:** the VaultAuth of every app follows its instance ([99cc10f](https://github.com/this-is-tobi/ohmlab/commit/99cc10f35557f7b45e737385c462c9e8c8c08afe))
* **deps:** update helm release loki to v21 ([27ba99e](https://github.com/this-is-tobi/ohmlab/commit/27ba99e25050a9e01501ccdc8dc23326997e7040))
* **instance-manager:** an instance that reads another instance's Vault ([24e6b0c](https://github.com/this-is-tobi/ohmlab/commit/24e6b0caa5e1d484ea4ccf240d276d543595a84c))
* **keycloak:** import only the realms the values keep ([85f7cab](https://github.com/this-is-tobi/ohmlab/commit/85f7cabb3e35fd3043e0ea46418a9036e4c538b8))
* **vault-operator:** admit only some source ranges on Vault's routes ([a7e0037](https://github.com/this-is-tobi/ohmlab/commit/a7e003720f623a3e307b8d73cb631c396a2e304b))
* **vault-operator:** run VSO alone on a cluster that reads a remote Vault ([9dc8fb7](https://github.com/this-is-tobi/ohmlab/commit/9dc8fb7591f0e6d44d1f5164aee432064f865307))
* **vault-operator:** spoke clusters declare their instances ([7ccb4df](https://github.com/this-is-tobi/ohmlab/commit/7ccb4df80236b0093b779db2b658e8bbca11c405))


### Bug Fixes

* **deps:** update ghcr.io/this-is-tobi/ohmlab/controller docker tag to v0.5.0 ([a3986a7](https://github.com/this-is-tobi/ohmlab/commit/a3986a78bc9a971d1c3e7cc9c1e0d238be3f4ea2))
* **deps:** update vso-utils docker tag to v2.3.0 ([e6645c7](https://github.com/this-is-tobi/ohmlab/commit/e6645c739b92c0b5a8cd4325c40c13ad76b2eb1f))
* **deps:** update vso-utils docker tag to v2.3.1 ([9d9a725](https://github.com/this-is-tobi/ohmlab/commit/9d9a725365cbeefa9b5f404a64f954cdfd5af05c))
* **gitea:** refuse plaintext Postgres clients ([e94d9c9](https://github.com/this-is-tobi/ohmlab/commit/e94d9c9d23b626f8f0a7e471825df046d238c6c9))
* **keycloak:** refuse plaintext Postgres clients ([5dee390](https://github.com/this-is-tobi/ohmlab/commit/5dee390541a7bd9aa5519cdf16a837e785d0dc0c))
* **vault-operator:** each Argo CD reads only its own tier's path ([f1ab1a0](https://github.com/this-is-tobi/ohmlab/commit/f1ab1a05ae239184afb33f52b88ba6e1a2dd44e2))
* **vaultwarden:** refuse plaintext Postgres clients ([4b3502a](https://github.com/this-is-tobi/ohmlab/commit/4b3502acd856f1d0f23a634ddb46eb1ed0c1b00c))

## [0.13.1](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.13.0...catalog-v0.13.1) (2026-11-04)


### Bug Fixes

* **deps:** update helm release argo-cd to v10.12.1 ([4ed6117](https://github.com/this-is-tobi/ohmlab/commit/4ed6117a3645325d6b457dc56a260fb5d018c5e3))
* **deps:** update helm release sops-secrets-operator to v0.29.1 ([c85de85](https://github.com/this-is-tobi/ohmlab/commit/c85de856ebd95b87f53af61b80e50682e64f3a43))
* **deps:** update kube-prometheus-stack docker tag to v92.18.0 ([a901378](https://github.com/this-is-tobi/ohmlab/commit/a901378f03eb32c544bc47635864e70d678cbdbc))

## [0.13.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.12.0...catalog-v0.13.0) (2026-11-04)


### Features

* **cert-manager:** opt-in internal CA for in-cluster TLS ([6d16f85](https://github.com/this-is-tobi/ohmlab/commit/6d16f854ed1da9b70c36ecc8db24999302aca4b6))
* **trust-manager:** opt-in bundle for the internal CA ([5e4d9a4](https://github.com/this-is-tobi/ohmlab/commit/5e4d9a42be751d059aaaf1e34104c6888e0a4b1d))


### Bug Fixes

* **catalog:** refuse plaintext Postgres clients in the apps without a live cluster ([2851d14](https://github.com/this-is-tobi/ohmlab/commit/2851d14b1ff6c4e61212ea9bf4be55bbb54ea1b6))
* **crowdsec:** refuse plaintext Postgres clients ([cb56ad5](https://github.com/this-is-tobi/ohmlab/commit/cb56ad51c614f09f872c0ab51c8ff48a281ea56a))
* **deps:** update backup-utils docker tag to v2.5.8 ([e18f790](https://github.com/this-is-tobi/ohmlab/commit/e18f790a32d7dbc5ee7d1b2c7f160ad88b2ddbd2))
* **deps:** update ghcr.io/cloudnative-pg/postgresql docker tag to v18.6-202611030838-standard-trixie ([68f4dc4](https://github.com/this-is-tobi/ohmlab/commit/68f4dc4099d095014c49081937461bd50bc0d3f3))
* **deps:** update helm release argo-cd to v10.11.7 ([c9a2825](https://github.com/this-is-tobi/ohmlab/commit/c9a28259df1ea6be0812ae8a607cd119c76e5bd2))
* **deps:** update helm release argo-cd to v10.12.0 ([5ff210b](https://github.com/this-is-tobi/ohmlab/commit/5ff210b4137d7a8bdf082cf82a4e910e82238917))
* **deps:** update helm release argo-workflows to v2.0.16 ([b92ca71](https://github.com/this-is-tobi/ohmlab/commit/b92ca710292e2f36befa195b2ab36a72fb93e1ec))
* **deps:** update helm release coder to v2.39.0 ([d203821](https://github.com/this-is-tobi/ohmlab/commit/d2038215071d30e309261b7243dd2828927a5e9a))
* **deps:** update helm release loki to v20.4.1 ([6a55740](https://github.com/this-is-tobi/ohmlab/commit/6a55740d292b1f7f8b80ade91fd096f497f73126))
* **deps:** update helm release sops-secrets-operator to v0.29.0 ([698559c](https://github.com/this-is-tobi/ohmlab/commit/698559c6c6340c7fc304f3d841c676a81dbf2d2b))
* **deps:** update helm release traefik to v42.3.0 ([0a5ce1c](https://github.com/this-is-tobi/ohmlab/commit/0a5ce1cecfee0c7efcff85be598ec74b8f3807af))
* **deps:** update helm release vaultwarden to v0.46.4 ([01bef37](https://github.com/this-is-tobi/ohmlab/commit/01bef37c84adf4416f7307b6ec9f60c3aecd460d))
* **deps:** update homepage docker tag to v0.2.1 ([0e44f60](https://github.com/this-is-tobi/ohmlab/commit/0e44f608878cf140f40e41bc222d902b60b5c6ac))
* **deps:** update kube-prometheus-stack docker tag to v92.17.1 ([9d74b8e](https://github.com/this-is-tobi/ohmlab/commit/9d74b8e3174c899131c20c9f1e9a5d151d000ac0))
* **deps:** update system-upgrade-controller docker tag to v0.1.1 ([09124d9](https://github.com/this-is-tobi/ohmlab/commit/09124d932a97240281e93d2c86492ca011291cd0))
* **deps:** update vso-utils docker tag to v2.2.1 ([c25e152](https://github.com/this-is-tobi/ohmlab/commit/c25e152bd42436258315afb828c423fbcd9d38c9))
* **mattermost:** refuse plaintext Postgres clients ([80c66fb](https://github.com/this-is-tobi/ohmlab/commit/80c66fb38843ed0d9f6c8a5c227985471563034d))
* **prometheus-stack:** refuse plaintext Postgres clients ([3951873](https://github.com/this-is-tobi/ohmlab/commit/39518732a34e61317f75914d23c28138681338b6))
* **trust-manager:** read Secrets only from its own namespace ([4319f2f](https://github.com/this-is-tobi/ohmlab/commit/4319f2f980212acd4c07dedcd7bb5e379f145be4))

## [0.12.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.11.0...catalog-v0.12.0) (2026-11-02)


### ⚠ BREAKING CHANGES

* **ohmlab:** the chart is no longer at utils/helm. An instance whose core.yaml gives the ohmlab app chartPath: utils/helm, or reads the chart from a catalog bundle by that path, now uses charts/ohmlab.

### Bug Fixes

* **deps:** update ghcr.io/cloudnative-pg/postgresql docker tag to v17.11-202611020810-standard-trixie ([95853fc](https://github.com/this-is-tobi/ohmlab/commit/95853fc99d00e013d010f10b7e582c2065cf2a0c))
* **kyverno:** bind the pod spec of the trivy exception without cel.bind ([d6e1759](https://github.com/this-is-tobi/ohmlab/commit/d6e1759c8f779f41aaa2673dd1eb94f55d4b9603))


### Code Refactoring

* **ohmlab:** move the bootstrap chart to charts/ohmlab ([c6c6630](https://github.com/this-is-tobi/ohmlab/commit/c6c663071ea73c727daca26de35f00b8fb99dd42))

## [0.11.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.10.0...catalog-v0.11.0) (2026-11-02)


### ⚠ BREAKING CHANGES

* an instance that lists ingress-nginx must drop the entry (moving to traefik or apisix if it is enabled) before taking this catalog revision: the entry would point at a chart that no longer exists, which validate-instance.yml refuses. An app whose Ingress relied on the nginx class default now gets traefik's.

### Features

* drop ingress-nginx from the catalog ([d3a3a76](https://github.com/this-is-tobi/ohmlab/commit/d3a3a768109dac6447fc34c8258c515d078c3cb4))
* **trivy-operator:** run infra assessment, its node-collector held to what it needs ([19aad49](https://github.com/this-is-tobi/ohmlab/commit/19aad49782a650c00906ec678e3e1f32c62ed82e))


### Bug Fixes

* **actions-runner-controller:** run the controller, listeners, runners and job pods non-root ([565291b](https://github.com/this-is-tobi/ohmlab/commit/565291b909438483a1f9648351f876e03ad0a2c5))
* **apisix:** run the gateway and the ingress controller with its ADC sidecar as non-root users ([d04d33d](https://github.com/this-is-tobi/ohmlab/commit/d04d33d2952444cb287a31146ac2c654efad8375))
* **deps:** update ghcr.io/actions/actions-runner docker tag to v2.338.2 ([ccb46a7](https://github.com/this-is-tobi/ohmlab/commit/ccb46a7d602bf02b3a90d141883ef1fdf167ff2a))
* **deps:** update ghcr.io/this-is-tobi/ohmlab/controller docker tag to v0.4.0 ([3142b3d](https://github.com/this-is-tobi/ohmlab/commit/3142b3df1b2c60abaa2bef366203f7be705d1321))
* **deps:** update helm release homepage to v0.2.0 ([beb83f2](https://github.com/this-is-tobi/ohmlab/commit/beb83f206ec707454c98811e3ddb8d5fa2be6eaa))
* **deps:** update helm release loki to v20.2.1 ([6f904ac](https://github.com/this-is-tobi/ohmlab/commit/6f904acb775f581259cc88f842c47e0f88f71778))
* **deps:** update helm release traefik to v42.2.0 ([db6b89c](https://github.com/this-is-tobi/ohmlab/commit/db6b89c24a405ce18a22ef863f402e5825ff09e5))
* **deps:** update helm release trivy-operator to v0.38.1 ([e147018](https://github.com/this-is-tobi/ohmlab/commit/e147018ba64ddee5e3d02274bef5342868ff5e8d))
* **deps:** update keycloak docker tag to v0.22.0 ([12b6e28](https://github.com/this-is-tobi/ohmlab/commit/12b6e284ed9b848574aad84dfe4f9303e302fa50))
* **deps:** update kube-prometheus-stack docker tag to v92.17.0 ([8942910](https://github.com/this-is-tobi/ohmlab/commit/8942910f39a9a49509b8bfca0d2b4645c135ad26))
* give argo-workflows, harbor, the mlflow proxy and sonarqube's init containers limits ([c77c687](https://github.com/this-is-tobi/ohmlab/commit/c77c687b2e2ab629f8edad47cd99463c057cbf2b))
* give argo-workflows, mlflow, outline and coder the restricted pod profile ([2e2e0db](https://github.com/this-is-tobi/ohmlab/commit/2e2e0db190d8627efa3084a2ff70e034b545ceef))
* give argocd-redis, the Prometheus admission Jobs, vault and the apisix controller limits ([e8f6046](https://github.com/this-is-tobi/ohmlab/commit/e8f6046554ca839feae8bd5d127f9e4b0e18a59b))
* **mlflow:** give oauth2-proxy its credentials from Vault through existingSecret ([3529a08](https://github.com/this-is-tobi/ohmlab/commit/3529a081461b485961f56beb247ae268037c98c6))
* **rustfs:** run RustFS under the container runtime's default seccomp profile ([3531516](https://github.com/this-is-tobi/ohmlab/commit/35315169fb2bc94571a7fe109f232bb5646f04d0))
* say lanOnly.sourceRange is required when lanOnly itself is null ([e8891c6](https://github.com/this-is-tobi/ohmlab/commit/e8891c696fc9b4faf0a3a2837d940faa39401620))
* **sonarqube:** drop the privileged sysctl init container, run the webapp download non-root ([e4b7d2d](https://github.com/this-is-tobi/ohmlab/commit/e4b7d2d792d936d21648c0f65a0210d568a15797))
* **teleport:** run the auth server, proxies and config-check Jobs as the image's non-root user ([1b171dd](https://github.com/this-is-tobi/ohmlab/commit/1b171dd9ec0caa3e671181de66c41ee133ac86ab))
* **trivy-operator:** run the operator and its scans non-root, against one shared database ([fe036d9](https://github.com/this-is-tobi/ohmlab/commit/fe036d9210cf87a45f049fe103c577d7e49bdd41))
* **vault-operator:** scrape the bank-vaults operator and the Vault Secrets Operator ([fd06a5f](https://github.com/this-is-tobi/ohmlab/commit/fd06a5f1f312dac7437c99a1ded1bfc9b0310059))
* **vaultwarden:** give the chart its values, a Postgres cluster and the restricted pod profile ([e982423](https://github.com/this-is-tobi/ohmlab/commit/e982423640c6dc73d9339b9c3dd1065663204434))

## [0.10.0](https://github.com/this-is-tobi/ohmlab/compare/catalog-v0.9.1...catalog-v0.10.0) (2026-11-01)


### ⚠ BREAKING CHANGES

* an instance must set lanOnly.sourceRange (traefik, and longhorn and cilium when their gateway is on) and cilium.k8sServiceHost. The bouncer's clientTrustedIPs and CrowdSec's whitelist no longer trust 192.168.1.0/24: an instance that relied on it sets its own ranges. The tenant argo-cd chart no longer opens the ApplicationSet webhook port; use networkPolicy.extraIngress.
* **instance-manager:** instance.env is now a segment of every secret's path and must be a lowercase DNS label; another value fails the manager's render.
* **keycloak:** the realm import moves from keycloakConfigCli.config.homelab.inline to realms.defaults, realms.system and realms.instance; an instance that overrides the old keys moves its overrides there.
* **vault-operator:** an instance that keeps its core secrets in its own KV mount must set systemMount to that mount's name in its vault-operator values before upgrading, or its core apps lose access to their secrets.
* a chart rendered without the instance-manager now falls back to the KV mount ohmlab, the realm ohmlab shown as Ohmlab and the Gateway ohmlab-gateway, and the Traefik Gateway follows names.gateway instead of names.traefikGateway.
* **instance-manager:** an instance that ran on the fixed names now gets names derived from its folder name. Before upgrading, pin in instance.yaml the ones that differ: names.vaultMount: homelab, names.keycloakRealm: <the realm stored in Vault>, names.keycloakRealmDisplayName: Homelab, names.gateway: homelab-gateway-traefik (Traefik) or homelab-gateway (APISIX, Cilium). names.traefikGateway is gone, and a folder name that is not a lowercase DNS label of at most 55 characters, or that is master, sys, auth, identity or cubbyhole, fails the manager render.

### Features

* **coder:** deliver coder's database and SSO secrets from Vault ([8893aed](https://github.com/this-is-tobi/ohmlab/commit/8893aeddcfc6451d338f51c21d2784c7b9fe971f))
* default every chart's Vault mount and path to the manager's ([401bd18](https://github.com/this-is-tobi/ohmlab/commit/401bd18fae8227acc5a0eb9d00f4a3e9c14c983f))
* fall back to the ohmlab names, with one Gateway name for every implementation ([22107ee](https://github.com/this-is-tobi/ohmlab/commit/22107eeba71535008e41673c0045041e3e9cc4d7))
* **instance-manager:** derive the instance's names from its name ([f5a0bd0](https://github.com/this-is-tobi/ohmlab/commit/f5a0bd074b3237f6fc737aa120dc35f46f2e9861))
* **instance-manager:** give each app its Vault mount and path prefix ([c3f2783](https://github.com/this-is-tobi/ohmlab/commit/c3f2783e20d9e078ea62964614d735b5358c4c49))
* **instance-manager:** pass the instance's names to every app as Helm parameters ([eb97308](https://github.com/this-is-tobi/ohmlab/commit/eb973089f9e25046eaf72945ba8cf8322a82d9fb))
* **keycloak:** import the ohmlab system realm next to the instance's ([c00f057](https://github.com/this-is-tobi/ohmlab/commit/c00f0573a0bd34938862e2409e63d60bfe7a63b1))
* **keycloak:** keep only the tenant apps' clients in the instance's realm ([b79ac13](https://github.com/this-is-tobi/ohmlab/commit/b79ac13fe74a460821081d3055302203c42ea872))
* **keycloak:** take the realm display name from the instance, with Homelab as default ([1197e69](https://github.com/this-is-tobi/ohmlab/commit/1197e691f5acdd150a370609b245173c4994cdde))
* no site-specific defaults in the charts ([dc6d37b](https://github.com/this-is-tobi/ohmlab/commit/dc6d37b03e5b78dadeb54abc4631fb86ca85918a))
* take the gateway names from the instance, with today's names as defaults ([a8f949c](https://github.com/this-is-tobi/ohmlab/commit/a8f949c25ef70a9df5329cde7647106a82be91ec))
* **vault-operator:** keep the core tier's secrets in the system mount ([e1b9d32](https://github.com/this-is-tobi/ohmlab/commit/e1b9d32a6abe332fd643d897460ed5b285a1633f))
* **vault-operator:** take the KV mount from the instance, with homelab as default ([6116407](https://github.com/this-is-tobi/ohmlab/commit/61164074c08b1b36fdb4a98ded555f4be62052ae))


### Bug Fixes

* **argo-cd:** open the ApplicationSet webhook only behind a route to it ([6e7c916](https://github.com/this-is-tobi/ohmlab/commit/6e7c91628fbecec5c8f67656972ebe119cacbe2f))
* **deps:** update etcd docker tag to v0.9.0 ([2cec347](https://github.com/this-is-tobi/ohmlab/commit/2cec347105bc6fdceef1911d9ba2a4eea8312e9b))
* **deps:** update helm release alloy to v1.15.0 ([59cec9b](https://github.com/this-is-tobi/ohmlab/commit/59cec9bc65763feb449483f25e5662e01999d1cd))
* **deps:** update helm release argo-workflows to v2.0.15 ([b2f98c5](https://github.com/this-is-tobi/ohmlab/commit/b2f98c5e8f412bbe327c99d4b4abd8af5633026f))
* **deps:** update helm release backup-utils to v2.5.7 ([902a52e](https://github.com/this-is-tobi/ohmlab/commit/902a52e57643ab5391388fd3657409590bb55005))
* **deps:** update helm release coder to v2.38.5 ([94f77c0](https://github.com/this-is-tobi/ohmlab/commit/94f77c0fda731a6ed106a6700c9a7fa3acdfa02e))
* **deps:** update helm release teleport-cluster to v18.11.8 ([a69a136](https://github.com/this-is-tobi/ohmlab/commit/a69a1363d21fc20da4d6d9a3d6369684fa0d17dc))
* **ohmlab-controller:** run the 0.3.1 controller built by the renamed repository ([3e8e6f8](https://github.com/this-is-tobi/ohmlab/commit/3e8e6f8954de9717d8bc39afb3ff08487b3c1264))

## [0.9.1](https://github.com/this-is-tobi/homelab/compare/catalog-v0.9.0...catalog-v0.9.1) (2026-10-28)


### Bug Fixes

* **ohmlab-controller:** pull the image from the ohmlab project scope ([c2ab1f2](https://github.com/this-is-tobi/homelab/commit/c2ab1f2042fe8c1b6c6caba53396d3ebfa94b1db))

## [0.9.0](https://github.com/this-is-tobi/homelab/compare/catalog-v0.8.0...catalog-v0.9.0) (2026-10-28)


### Features

* **kyverno:** verify the images published under the ohmlab project scope ([aa7fa5e](https://github.com/this-is-tobi/homelab/commit/aa7fa5e086c5c010bac7c9d195833cffc61aa761))

## [0.8.0](https://github.com/this-is-tobi/homelab/compare/catalog-v0.7.0...catalog-v0.8.0) (2026-10-28)


### Features

* **longhorn:** extra StorageClasses by replica count, and a two-replica one for the homelab ([d3e1296](https://github.com/this-is-tobi/homelab/commit/d3e12963d35088b75ec5ec87f10a786608d5ca4e))


### Bug Fixes

* **deps:** update cnpg postgres images ([c8afdd1](https://github.com/this-is-tobi/homelab/commit/c8afdd17bf31560c4a7ff41ec9939ca0f93f942e))
* **deps:** update helm release argo-cd to v10.11.3 ([2a92810](https://github.com/this-is-tobi/homelab/commit/2a92810faee22320db288ab5d952e816d256d7be))
* **deps:** update helm release argo-cd to v10.11.6 ([ee50d8e](https://github.com/this-is-tobi/homelab/commit/ee50d8e33bfed1ab40f5c64eb6891f8909a0aeba))
* **deps:** update helm release coder to v2.38.3 ([71253cf](https://github.com/this-is-tobi/homelab/commit/71253cf8ff7ff476d017089e0a4e35d36c525bf6))
* **deps:** update helm release loki to v20.0.2 ([aef167c](https://github.com/this-is-tobi/homelab/commit/aef167c9a87237c174fdf39ef1225b0480e1f1f0))
* **deps:** update helm release trust-manager to v0.26.0 ([4846c0e](https://github.com/this-is-tobi/homelab/commit/4846c0e1f916a688993762358e5798b1f5de82ba))
* **deps:** update kube-prometheus-stack docker tag to v92.14.0 ([ae72298](https://github.com/this-is-tobi/homelab/commit/ae72298bb9f2b8d88bb7e603970c470530a47881))
* **deps:** update kube-prometheus-stack docker tag to v92.14.1 ([f8ab070](https://github.com/this-is-tobi/homelab/commit/f8ab07077894b7d4b61bae228e4794d85c4ad208))
* **prometheus-stack:** keep Prometheus's TSDB off NFS and out of snapshots ([28da936](https://github.com/this-is-tobi/homelab/commit/28da936d6430c7fbbb3bbab7a095d46f53c05e90))

## [0.7.0](https://github.com/this-is-tobi/homelab/compare/catalog-v0.6.0...catalog-v0.7.0) (2026-10-26)


### ⚠ BREAKING CHANGES

* **vault-operator:** the vault-operator chart no longer writes ohmlab.vault.secrets by itself. Enable the ohmlab-controller app with its Vault target, and ohmlab.controller.enabled and ohmlab.vault.seeds.enabled in the vault-operator values, before upgrading (docs/08-controller.md, "Migrating from the post-config Job"). After the upgrade, delete the leftover Vault role and policy by hand: `vault delete auth/kubernetes/role/vault-post-config` and `vault policy delete vault-post-config`.

### Features

* **deps:** update helm release loki to v20 ([2340ccf](https://github.com/this-is-tobi/homelab/commit/2340ccfa6578e4bceb14859a0bc2e4c8dfaa5f4d))
* **ohmlab-controller:** log in to Vault with a token meant for Vault only ([3bb3b0a](https://github.com/this-is-tobi/homelab/commit/3bb3b0af394cef10b46b6348e1f09577b02102aa))
* **vault-operator:** accept only Vault-audience tokens on the controller's role ([977e502](https://github.com/this-is-tobi/homelab/commit/977e502230e5e5a72d7a34794fb0a04a0cd623ba))
* **vault-operator:** accept only Vault-audience tokens on the VSO roles ([be2bc05](https://github.com/this-is-tobi/homelab/commit/be2bc050b1846bb27898124db856472e8c200891))
* **vso:** log in to Vault with a token meant for Vault only ([f1bc178](https://github.com/this-is-tobi/homelab/commit/f1bc1785c172448c33e97798b64b18efcd80b634))


### Bug Fixes

* **deps:** update ghcr.io/this-is-tobi/homelab/ohmlab-controller docker tag to v0.3.0 ([cfecae2](https://github.com/this-is-tobi/homelab/commit/cfecae2ffe32f1b1ede03ae7a1d0900087bc5e86))
* **deps:** update helm release loki to v19.4.0 ([8e55ccb](https://github.com/this-is-tobi/homelab/commit/8e55ccbfeb4401eef0016c0f896a705922743445))
* **deps:** update helm release loki to v20.0.1 ([7f5021c](https://github.com/this-is-tobi/homelab/commit/7f5021c47a27a99f470c57578edfcd4727015528))
* **deps:** update helm release rustfs to v1.0.4 ([c67d41b](https://github.com/this-is-tobi/homelab/commit/c67d41b7ef0a917e08c8cd36236cfb2cfe2f1b32))
* **ohmlab-controller:** let an adopter enable the controller as documented ([e34aa25](https://github.com/this-is-tobi/homelab/commit/e34aa2512d7ad5f8e8be1e73a67bff67558e6bbb))
* **vault-operator:** sync the VaultSeeds after the rest of the app ([2d0da14](https://github.com/this-is-tobi/homelab/commit/2d0da14454a4db0d61ec83c88d2cd9e1aacb26fa))


### Miscellaneous Chores

* **vault-operator:** retire the post-config Job ([0de8d27](https://github.com/this-is-tobi/homelab/commit/0de8d27b05333000b84df15f91c248d5478cf008))

## [0.6.0](https://github.com/this-is-tobi/homelab/compare/catalog-v0.5.0...catalog-v0.6.0) (2026-10-25)


### Features

* **ohmlab-controller:** add the controller's chart ([b2d121b](https://github.com/this-is-tobi/homelab/commit/b2d121b4e8d4bc0c7fce3fc7802482a79e2482c5))
* **ohmlab-controller:** run the controller in shadow on the homelab ([10353a1](https://github.com/this-is-tobi/homelab/commit/10353a1333116b81077d8bf7ab04db7916919e45))
* **utils:** add the VaultSeed API and an ohmlab validate command ([eefe372](https://github.com/this-is-tobi/homelab/commit/eefe372ce6d10bf8d9fcb68b5c1c02b2c505c2bf))
* **vault-operator:** apply identity groups through bank-vaults ([926990c](https://github.com/this-is-tobi/homelab/commit/926990ce5a46a3c6084b24d8cdcfdda7e58ae8d6))
* **vault-operator:** grant the controller its policy and render VaultSeed objects ([28c4b6c](https://github.com/this-is-tobi/homelab/commit/28c4b6c94dc4be24062cb36de71f858d7c8ba5ae))


### Bug Fixes

* **deps:** update dependency hashicorp/vault to v2.2.1 ([bf51040](https://github.com/this-is-tobi/homelab/commit/bf5104090ed1a3334b9352419f5b2fe55f50f1bd))
* **deps:** update gha-runner-scale-set docker tag to v0.15.1 ([8e8c4d6](https://github.com/this-is-tobi/homelab/commit/8e8c4d6848cfc4a43f3edc5a0f83f8e9c3503cb7))
* **deps:** update gha-runner-scale-set-controller docker tag to v0.15.1 ([604bbf8](https://github.com/this-is-tobi/homelab/commit/604bbf81500247672c2624a7a463b1f0b265aacf))
* **deps:** update ghcr.io/this-is-tobi/mirror/outline docker tag to v1.12.0 ([c008f8f](https://github.com/this-is-tobi/homelab/commit/c008f8f2dc88d484bb9b00f5eb5597d00e7dcef7))
* **deps:** update helm release alloy to v1.14.3 ([d2e9401](https://github.com/this-is-tobi/homelab/commit/d2e940140ae773d3c4f4c32b24c90a4208ddb0eb))
* **deps:** update helm release argo-cd to v10.11.1 ([b105631](https://github.com/this-is-tobi/homelab/commit/b105631701e6f48e724084787326616670f6822d))
* **deps:** update helm release cert-manager to v1.21.3 ([a3306df](https://github.com/this-is-tobi/homelab/commit/a3306df9733521f8b79ac65548152003a0729770))
* **deps:** update helm release cilium to v1.20.4 ([fd21c68](https://github.com/this-is-tobi/homelab/commit/fd21c6863d6754165010287c37061432052ce182))
* **deps:** update helm release coder to v2.38.2 ([7ae231a](https://github.com/this-is-tobi/homelab/commit/7ae231ab695564a906dd06c2bc729bb1793b4b58))
* **deps:** update helm release loki to v19.2.1 ([fee28fb](https://github.com/this-is-tobi/homelab/commit/fee28fbd87a140a6675076270d2c41b5a393da13))
* **deps:** update helm release loki to v19.3.0 ([201d34f](https://github.com/this-is-tobi/homelab/commit/201d34f85ec7e3490d3b1e7efb66d498a883863f))
* **deps:** update kube-prometheus-stack docker tag to v92.13.1 ([b657983](https://github.com/this-is-tobi/homelab/commit/b657983e2fd114c1222f74ecca511a7c6233e8bb))

## [0.5.0](https://github.com/this-is-tobi/homelab/compare/catalog-v0.4.0...catalog-v0.5.0) (2026-10-22)


### Features

* **deps:** update helm release loki to v19 ([ec858cf](https://github.com/this-is-tobi/homelab/commit/ec858cfc8afc675faba3b7c10762f1b4fd48bc0e))


### Bug Fixes

* **deps:** update ghcr.io/this-is-tobi/homelab/ohmlab docker tag to v0.1.3 ([9725091](https://github.com/this-is-tobi/homelab/commit/97250913848266ad2c57e10da24ed567f34d1668))
* **deps:** update helm release alloy to v1.14.1 ([553eb30](https://github.com/this-is-tobi/homelab/commit/553eb30fcf1d18954a19d13d67b1e5ba9f93bd7d))
* **deps:** update helm release alloy to v1.14.2 ([c60e364](https://github.com/this-is-tobi/homelab/commit/c60e3643ecab98de10835671c984517190f2e4a0))
* **deps:** update helm release argo-workflows to v2.0.14 ([ef98033](https://github.com/this-is-tobi/homelab/commit/ef98033700a5136953dd76744f533be28adf8ca7))
* **deps:** update helm release teleport-cluster to v18.11.7 ([52a2244](https://github.com/this-is-tobi/homelab/commit/52a2244271b355c75d05ed93205b9ff55000819c))
* **deps:** update helm release traefik to v42.1.3 ([ec6165e](https://github.com/this-is-tobi/homelab/commit/ec6165ea0f73a643eab23d7a0566a360365c75a4))
* **deps:** update keycloak docker tag to v0.21.49 ([eedbf75](https://github.com/this-is-tobi/homelab/commit/eedbf754cdf8f3f7b76292754059f4206ef21a85))
* **deps:** update kube-prometheus-stack docker tag to v92.11.0 ([9b3e7b6](https://github.com/this-is-tobi/homelab/commit/9b3e7b6b938156e5bcd00c1a50ebe42229c6dc6f))
* **deps:** update valkey docker tag to v0.25.15 ([8dbfb81](https://github.com/this-is-tobi/homelab/commit/8dbfb812f316dda3c35d7ca7f0bf942859a80ee5))
* **deps:** update valkey docker tag to v0.25.16 ([48b9d4b](https://github.com/this-is-tobi/homelab/commit/48b9d4b4aaa4f6cebd33e13a14166038678640f7))

## [0.4.0](https://github.com/this-is-tobi/homelab/compare/catalog-v0.3.1...catalog-v0.4.0) (2026-10-21)


### Features

* **deps:** update helm release traefik to v42 ([75874d4](https://github.com/this-is-tobi/homelab/commit/75874d47e967d0d6a531a4662b652092c0b35dd8))


### Bug Fixes

* **deps:** update cnpg postgres images ([d37ff3d](https://github.com/this-is-tobi/homelab/commit/d37ff3d7f95b1c2df1ee191179d018eb77816d48))
* **deps:** update ghcr.io/this-is-tobi/homelab/ohmlab docker tag to v0.1.2 ([ef269da](https://github.com/this-is-tobi/homelab/commit/ef269da2d0d629ca64175660a4fb2e78bf4a6d76))
* **deps:** update helm release coder to v2.38.1 ([ce7a7fb](https://github.com/this-is-tobi/homelab/commit/ce7a7fbf9e70b40e9602a54d587d1dc1117dad69))
* **deps:** update helm release kyverno to v3.9.2 ([6425cf9](https://github.com/this-is-tobi/homelab/commit/6425cf9ca49353fb48893f5eacfbc2772fc4b7da))
* **deps:** update helm release loki to v18.17.0 ([ecb6a52](https://github.com/this-is-tobi/homelab/commit/ecb6a52c095fda5493358790273e6e74efae4860))
* **deps:** update helm release loki to v18.17.1 ([b6410ae](https://github.com/this-is-tobi/homelab/commit/b6410ae16f7f9da6a1a5a8f4f3ef9aa85aca6735))
* **deps:** update helm release rustfs to v1.0.3 ([0f2abbe](https://github.com/this-is-tobi/homelab/commit/0f2abbea8d89f30a8e4191960420538e11237406))
* **deps:** update helm release teleport-cluster to v18.11.6 ([03f0362](https://github.com/this-is-tobi/homelab/commit/03f0362abe47f7c4f9fe1ed76826068683148bd1))
* **deps:** update helm release vault-secrets-operator to v1.6.2 ([2e3dcbb](https://github.com/this-is-tobi/homelab/commit/2e3dcbb3f37e83fd5ac878d869806fc3ae43e55c))
* **deps:** update keycloak docker tag to v0.21.48 ([edce52e](https://github.com/this-is-tobi/homelab/commit/edce52e9e75006ccc3c526de8763fa287aa0a148))
* **deps:** update kube-prometheus-stack docker tag to v92.10.1 ([1deabbb](https://github.com/this-is-tobi/homelab/commit/1deabbbdfe929369abf62cb29ec0d304971b7c20))

## [0.3.1](https://github.com/this-is-tobi/homelab/compare/catalog-v0.3.0...catalog-v0.3.1) (2026-10-16)


### Bug Fixes

* **deps:** update cnpg postgres images ([cc51a5c](https://github.com/this-is-tobi/homelab/commit/cc51a5cfe497c46adeff7fbec3d9893484bb1930))
* **deps:** update dependency hashicorp/vault to v2.2.0 ([c90661c](https://github.com/this-is-tobi/homelab/commit/c90661c7e2f978b138fa38541e92bcfae494c01f))
* **deps:** update ghcr.io/this-is-tobi/mirror/outline docker tag to v1.11.0 ([162f88d](https://github.com/this-is-tobi/homelab/commit/162f88dd7a693b2e82feb411161506b3167dab6d))
* **deps:** update helm release apisix to v2.18.1 ([5f333eb](https://github.com/this-is-tobi/homelab/commit/5f333eb99981e601966fe60fec464625cf33f422))
* **deps:** update helm release apisix to v2.18.2 ([43413ff](https://github.com/this-is-tobi/homelab/commit/43413ffa518a9fc2c2ee7016e7aef820e9ee37a2))
* **deps:** update helm release argo-cd to v10.10.3 ([bf4573b](https://github.com/this-is-tobi/homelab/commit/bf4573b0575661f4e1fef77b566ecb4602b67d0d))
* **deps:** update helm release argo-cd to v10.10.5 ([d8f595a](https://github.com/this-is-tobi/homelab/commit/d8f595a31caf9446511aa1f169eb18e8902134d1))
* **deps:** update helm release argo-workflows to v2.0.13 ([55dfa71](https://github.com/this-is-tobi/homelab/commit/55dfa719e38b000cd527e05493e6d20f905f415f))
* **deps:** update helm release cilium to v1.20.3 ([e49033b](https://github.com/this-is-tobi/homelab/commit/e49033b432a378e42d6c9d7f79b86dd8b0a0fe36))
* **deps:** update helm release harbor to v1.19.4 ([f6e7da4](https://github.com/this-is-tobi/homelab/commit/f6e7da43818018b6742a572088b155b3a95b5627))
* **deps:** update helm release loki to v18.16.2 ([6bceaac](https://github.com/this-is-tobi/homelab/commit/6bceaac86205e2a979478b53b00a7a9db59248a0))
* **deps:** update helm release mattermost-team-edition to v6.6.109 ([e830f03](https://github.com/this-is-tobi/homelab/commit/e830f03a6fdb416b342135cf70e7c6ee25c3e2ec))
* **deps:** update helm release rustfs to v1.0.2 ([2d2a094](https://github.com/this-is-tobi/homelab/commit/2d2a094e8116f62dc3168afa9d5de28743311dff))
* **deps:** update helm release teleport-cluster to v18.11.4 ([5673a88](https://github.com/this-is-tobi/homelab/commit/5673a88927bcfa2ad9a5afb627108078bc0433a9))
* **deps:** update kube-prometheus-stack docker tag to v92.4.0 ([af73a24](https://github.com/this-is-tobi/homelab/commit/af73a240f236fa0dc005a70d77e49b56930137a8))
* **deps:** update kube-prometheus-stack docker tag to v92.6.0 ([8a6efd0](https://github.com/this-is-tobi/homelab/commit/8a6efd045cedba90cc006def47e9a02cf74600ba))
* **deps:** update kube-prometheus-stack docker tag to v92.7.0 ([1be5967](https://github.com/this-is-tobi/homelab/commit/1be5967e482dc466eaa3f5dd7bb3e639253524db))

## [0.3.0](https://github.com/this-is-tobi/homelab/compare/catalog-v0.2.1...catalog-v0.3.0) (2026-10-11)


### Features

* **homepage:** use the hardened this-is-tobi homepage chart ([4e612e6](https://github.com/this-is-tobi/homelab/commit/4e612e64412963258540755123902658c79c2534))

## [0.2.1](https://github.com/this-is-tobi/homelab/compare/catalog-v0.2.0...catalog-v0.2.1) (2026-10-10)


### Bug Fixes

* **deps:** update ghcr.io/this-is-tobi/homelab/ohmlab docker tag to v0.1.1 ([75f2013](https://github.com/this-is-tobi/homelab/commit/75f2013cced9a85926d95d1f72f55ababea52ea6))
* **deps:** update kube-prometheus-stack docker tag to v92.3.0 ([7a38bfb](https://github.com/this-is-tobi/homelab/commit/7a38bfb5f906e6c512d26d9a654dab3ed65fee88))

## [0.2.0](https://github.com/this-is-tobi/homelab/compare/catalog-v0.1.0...catalog-v0.2.0) (2026-10-09)


### Features

* **kyverno:** replace every ClusterPolicy and legacy exception with CEL policies ([1794f9d](https://github.com/this-is-tobi/homelab/commit/1794f9da2f2a8b15062f93e877600d6fc7a2caad))


### Bug Fixes

* **deps:** update dependency hashicorp/vault to v2.1.2 ([bc42eb6](https://github.com/this-is-tobi/homelab/commit/bc42eb682aced7bd9780dae0754d65512b6e335c))
* **deps:** update helm release alloy to v1.13.1 ([d07aaf2](https://github.com/this-is-tobi/homelab/commit/d07aaf22df45b7e2591be15488b2780893af05b7))
* **deps:** update helm release argo-cd to v10.10.2 ([fa23f1a](https://github.com/this-is-tobi/homelab/commit/fa23f1ac16236af543136cfc2e6187df4777f463))
* **deps:** update helm release argo-workflows to v2.0.12 ([f0a355f](https://github.com/this-is-tobi/homelab/commit/f0a355f1f55350295f5b2c6ce3e33aeb7b516bf0))
* **deps:** update helm release loki to v18.15.1 ([956cc0b](https://github.com/this-is-tobi/homelab/commit/956cc0bd9f164bfd1d2c33dedfa6bd0c6fdd1787))
* **deps:** update helm release traefik to v41.7.1 ([8849af6](https://github.com/this-is-tobi/homelab/commit/8849af61ec9ca666f7d06aa608b1c1d46c464387))
* **deps:** update keycloak docker tag to v0.21.46 ([7ddb817](https://github.com/this-is-tobi/homelab/commit/7ddb8176a854a8426442277f718809ecc367a4bb))
* **deps:** update kube-prometheus-stack docker tag to v92.2.0 ([6e5c247](https://github.com/this-is-tobi/homelab/commit/6e5c24757bfcd85b18d1521c7a3f56284a482093))
* **kyverno:** read the CEL policy metrics in the denial alert and the dashboard ([72a5905](https://github.com/this-is-tobi/homelab/commit/72a59057693d2f8e9f5d8c2363654b1b00a65398))

## 0.1.0 (2026-10-06)


### Features

* **actions-runner-controller:** deliver the GitHub App from Vault ([25830cd](https://github.com/this-is-tobi/homelab/commit/25830cd8b946be3490905c2fac0657ad129a07e1))
* **instance-manager:** take an app's chart from a named registry ([128d483](https://github.com/this-is-tobi/homelab/commit/128d48388550180eb051cd95b7321708abdf761f))
* **instance-manager:** take charts from a bundle catalog ([0d2d992](https://github.com/this-is-tobi/homelab/commit/0d2d992e0acf4af4d145c9750d1bcaf068d05bb1))


### Bug Fixes

* **actions-runner-controller:** key the runner values by the dependency aliases ([9de40e0](https://github.com/this-is-tobi/homelab/commit/9de40e0549b2f3633b110f77dee09551f9686f24))
* **example:** make the example Vault config agree with the chart defaults ([a7ac740](https://github.com/this-is-tobi/homelab/commit/a7ac740fdf4f683cb7fc308a369e981175d31334))
* **vso:** keep the whole Vault path out of every Secret the operator writes ([1642b88](https://github.com/this-is-tobi/homelab/commit/1642b88a80be1cb96bd736f70eca3adfded6e251))
