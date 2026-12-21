import { computed, defineComponent, reactive, ref } from 'vue';
import { RouterLink, useRouter } from 'vue-router';
import {
	Cloud,
	Globe,
	Pause,
	Play,
	Plus,
	RefreshCw,
	Search,
	Server,
	Settings,
	ShieldCheck,
	Trash2,
	X,
} from '@lucide/vue';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
	client,
	errorMessage,
	nodes,
	notify,
	refreshOverview,
	SELECT,
	systemInfo,
	t,
	zones,
	type ZoneSummary,
} from '@/lib/api';
import p from '@/styles/pages.module.scss';

export default defineComponent({
	name: 'ZonesPage',
	setup() {
		const router = useRouter();
		const search = ref('');
		const showCreate = ref(false);
		const busyId = ref('');
		const creating = ref(false);

		const createForm = reactive({
			name: '',
			pattern: 'default',
			primaryNs: '',
			adminEmail: '',
			nameserversText: '',
			proxyIpv4Text: '',
			proxyIpv6Text: '',
			flattenMode: 'apex',
			bindContent: '',
		});

		const filteredZones = computed(() => {
			const q = search.value.trim().toLowerCase();
			if (!q) return zones.value;
			return zones.value.filter(
				(z) => z.name.toLowerCase().includes(q) || z.pattern.toLowerCase().includes(q),
			);
		});

		const totalProxied = computed(() =>
			zones.value.reduce((acc, z) => acc + Number(z.proxiedCount || 0), 0),
		);

		const healthyNodes = computed(() => nodes.value.filter((n) => n.healthy).length);

		function parseList(raw: string): string[] {
			return raw
				.split(/[\s,]+/)
				.map((v) => v.trim())
				.filter(Boolean);
		}

		function resetCreateForm() {
			createForm.name = '';
			createForm.pattern = 'default';
			createForm.primaryNs = '';
			createForm.adminEmail = '';
			createForm.nameserversText = '';
			createForm.proxyIpv4Text = '';
			createForm.proxyIpv6Text = '';
			createForm.flattenMode = 'apex';
			createForm.bindContent = '';
		}

		async function submitCreate(e: Event) {
			e.preventDefault();
			const domain = createForm.name.trim().toLowerCase().replace(/\.+$/, '');
			if (!domain) {
				notify(t('请输入有效域名，例如 example.com', 'Please enter a valid domain name'), true);
				return;
			}
			creating.value = true;
			try {
				const ipv4 = parseList(createForm.proxyIpv4Text);
				const ipv6 = parseList(createForm.proxyIpv6Text);
				const ns = parseList(createForm.nameserversText);
				const created = await client.createZone({
					input: {
						name: domain,
						pattern: createForm.pattern.trim() || null,
						primaryNs: createForm.primaryNs.trim() || null,
						adminEmail: createForm.adminEmail.trim() || null,
						nameservers: ns.length > 0 ? ns : null,
						proxyIpv4Pool: ipv4.length > 0 ? ipv4 : null,
						proxyIpv6Pool: ipv6.length > 0 ? ipv6 : null,
						flattenMode: createForm.flattenMode || 'apex',
						bindContent: createForm.bindContent.trim() || null,
					},
					$select: SELECT.zoneDetail,
				});
				notify(t(`域名 ${created.name} 已创建并触发 NSD 同步`, `Domain ${created.name} created and synced`));
				showCreate.value = false;
				resetCreateForm();
				await refreshOverview();
				await router.push({ name: 'records', params: { id: created.id } });
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				creating.value = false;
			}
		}

		async function syncZoneNow(z: ZoneSummary) {
			busyId.value = z.id;
			try {
				const report = await client.syncZone({
					id: z.id,
					force: true,
					$select: SELECT.syncReport,
				});
				const st = (report.syncStatus || 'synced').toUpperCase();
				notify(
					t(
						`${z.name} 同步完成：${st} (Serial ${String(report.serial)})`,
						`${z.name} sync ${st} (Serial ${String(report.serial)})`,
					),
					report.syncStatus === 'failed',
				);
				await refreshOverview();
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				busyId.value = '';
			}
		}

		async function togglePause(z: ZoneSummary) {
			busyId.value = z.id;
			try {
				await client.updateZoneSettings({
					input: {
						id: z.id,
						paused: !z.paused,
						pattern: null,
						primaryNs: null,
						adminEmail: null,
						soaRefresh: null,
						soaRetry: null,
						soaExpire: null,
						soaMinimum: null,
						defaultTtl: null,
						flattenMode: null,
						proxyIpv4Pool: null,
						proxyIpv6Pool: null,
						proxyCnameTarget: null,
						catalogEnabled: null,
						catalogGroup: null,
						nameservers: null,
					},
					$select: SELECT.zoneDetail,
				});
				notify(
					!z.paused
						? t(`已暂停 ${z.name} 的 NSD 推送`, `Paused syncing for ${z.name}`)
						: t(`已恢复 ${z.name} 的 NSD 推送`, `Resumed syncing for ${z.name}`),
				);
				await refreshOverview();
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				busyId.value = '';
			}
		}

		async function removeZone(z: ZoneSummary) {
			if (
				!window.confirm(
					t(
						`确定要删除域名 ${z.name} 吗？这将从所有关联 NSD 节点移除该权威区。`,
						`Delete domain ${z.name}? This will remove the zone from all NSD nodes.`,
					),
				)
			) {
				return;
			}
			busyId.value = z.id;
			try {
				await client.deleteZone({ id: z.id });
				notify(t(`已删除域名 ${z.name}`, `Deleted domain ${z.name}`));
				await refreshOverview();
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				busyId.value = '';
			}
		}

		return () => (
			<div class={p.page}>
				<div class={p.pageHeader}>
					<div>
						<h1>{t('权威域名总览', 'Authoritative Domains')}</h1>
						<p class={p.subtitle}>
							{t(
								'对齐 Cloudflare DNS 的 NSD 权威解析控制平面 · Luxo 二进制协议 + Hidden Primary / Zonefile 双同步引擎',
								'Cloudflare-aligned authoritative DNS control plane for NSD · Luxo Binary RPC + Hidden Primary / Zonefile sync',
							)}
						</p>
					</div>
					<div class={p.headerActions}>
						<RouterLink to="/cluster">
							<Button variant="outline" size="sm">
								<Server size={14} />
								{t('管理 NSD 节点', 'NSD Cluster')}
							</Button>
						</RouterLink>
						<Button size="sm" onClick={() => (showCreate.value = true)}>
							<Plus size={14} />
							{t('添加域名', 'Add a site')}
						</Button>
					</div>
				</div>

				<div class={p.kpiGrid}>
					<div class={p.kpiCard}>
						<span>{t('托管域名 (Zones)', 'Hosted Domains')}</span>
						<strong>{zones.value.length}</strong>
						<small>
							{systemInfo.value?.syncDriver
								? `${t('同步驱动', 'Driver')}: ${systemInfo.value.syncDriver}`
								: t('权威主控', 'Authoritative')}
						</small>
					</div>
					<div class={p.kpiCard}>
						<span>{t('DNS 记录总数', 'Total Records')}</span>
						<strong>{String(systemInfo.value?.recordCount ?? 0)}</strong>
						<small>{t('支持 19 种 RR 类型与自动扁平化', '19 RR types & CNAME flattening')}</small>
					</div>
					<div class={p.kpiCard}>
						<span>{t('小黄云代理记录', 'Proxied Records')}</span>
						<strong style={{ color: 'var(--cf-orange)' }}>{totalProxied.value}</strong>
						<small>{t('动态映射至 Edge Proxy Pool', 'Compiled to Edge Proxy Pool')}</small>
					</div>
					<div class={p.kpiCard}>
						<span>{t('健康 NSD 节点', 'Healthy NSD Nodes')}</span>
						<strong>
							{healthyNodes.value} / {nodes.value.length}
						</strong>
						<small class={p.mono}>
							{systemInfo.value?.primaryListenAddr
								? `Primary ${systemInfo.value.primaryListenAddr}`
								: t('未配置 Hidden Primary', 'No Hidden Primary')}
						</small>
					</div>
				</div>

				<div class={p.panel}>
					<div class={p.toolbar}>
						<div class={p.searchWrap}>
							<Search size={15} />
							<input
								placeholder={t('搜索域名或 NSD Pattern…', 'Search domains or NSD pattern…')}
								value={search.value}
								onInput={(e) => (search.value = (e.target as HTMLInputElement).value)}
							/>
						</div>
						<Button variant="outline" size="sm" onClick={() => void refreshOverview()}>
							<RefreshCw size={14} />
							{t('刷新', 'Refresh')}
						</Button>
					</div>

					{filteredZones.value.length === 0 ? (
						<div class={p.emptyState}>
							<Globe size={36} />
							<h3>{t('尚未添加权威域名', 'No domains configured yet')}</h3>
							<p>
								{nodes.value.length === 0
									? t(
											'建议先前往「NSD 节点与协议运维」接入 NSD 控制节点，再添加首个域名。',
											'Connect an NSD node in NSD Cluster & Ops first, then add your first domain.',
										)
									: t('立即添加您的第一个域名，支持粘贴 BIND 文件一键导入。', 'Add your first domain with optional BIND zone import.')}
							</p>
							<div style={{ display: 'flex', gap: '8px', marginTop: '6px' }}>
								{nodes.value.length === 0 && (
									<RouterLink to="/cluster">
										<Button variant="outline" size="sm">
											<Server size={14} />
											{t('接入 NSD 节点', 'Connect NSD Node')}
										</Button>
									</RouterLink>
								)}
								<Button size="sm" onClick={() => (showCreate.value = true)}>
									<Plus size={14} />
									{t('添加域名', 'Add Domain')}
								</Button>
							</div>
						</div>
					) : (
						<div class={p.tableWrap}>
							<table class={p.table}>
								<thead>
									<tr>
										<th>{t('域名', 'Domain')}</th>
										<th>{t('同步状态', 'Sync Status')}</th>
										<th>SOA Serial</th>
										<th>{t('记录 / 代理', 'Records / Proxied')}</th>
										<th>DNSSEC</th>
										<th>{t('扁平化策略', 'Flattening')}</th>
										<th style={{ textAlign: 'right' }}>{t('操作', 'Actions')}</th>
									</tr>
								</thead>
								<tbody>
									{filteredZones.value.map((z) => {
										const pillClass =
											z.syncStatus === 'synced'
												? p.pillOk
												: z.syncStatus === 'failed'
													? p.pillErr
													: p.pillWarn;
										return (
											<tr key={z.id}>
												<td>
													<div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
														<RouterLink
															to={{ name: 'records', params: { id: z.id } }}
															style={{ fontWeight: 650, color: 'var(--cf-accent)' }}
														>
															{z.name}
														</RouterLink>
														{z.paused && <Badge variant="secondary">{t('已暂停', 'Paused')}</Badge>}
													</div>
													<div style={{ fontSize: '11.5px', color: 'var(--cf-muted)' }}>
														pattern: <span class={p.mono}>{z.pattern || 'default'}</span>
													</div>
												</td>
												<td>
													<span class={pillClass}>
														{z.syncStatus.toUpperCase()} · {String(z.syncedNodes)}/{String(z.totalNodes)}
													</span>
												</td>
												<td class={p.mono}>{String(z.serial)}</td>
												<td>
													<strong>{String(z.recordCount)}</strong>
													{Number(z.proxiedCount) > 0 && (
														<span
															style={{
																marginLeft: '8px',
																color: 'var(--cf-orange)',
																fontSize: '12px',
																display: 'inline-flex',
																alignItems: 'center',
																gap: '3px',
															}}
														>
															<Cloud size={12} />
															{String(z.proxiedCount)}
														</span>
													)}
												</td>
												<td>
													{z.dnssecEnabled ? (
														<span class={p.pillOk}>
															<ShieldCheck size={12} />
															ON
														</span>
													) : (
														<span style={{ color: 'var(--cf-muted)', fontSize: '12px' }}>OFF</span>
													)}
												</td>
												<td class={p.mono}>{z.flattenMode}</td>
												<td>
													<div class={p.inlineActions}>
														<RouterLink to={{ name: 'records', params: { id: z.id } }}>
															<Button variant="outline" size="xs">
																{t('管理记录', 'Records')}
															</Button>
														</RouterLink>
														<RouterLink to={{ name: 'settings', params: { id: z.id } }}>
															<button class={p.iconBtn} title={t('DNS 设置', 'DNS Settings')}>
																<Settings size={15} />
															</button>
														</RouterLink>
														<button
															class={p.iconBtn}
															disabled={busyId.value === z.id}
															onClick={() => void syncZoneNow(z)}
															title={t('立即强制同步 NSD', 'Force sync to NSD')}
														>
															<RefreshCw size={15} />
														</button>
														<button
															class={p.iconBtn}
															disabled={busyId.value === z.id}
															onClick={() => void togglePause(z)}
															title={z.paused ? t('恢复同步', 'Resume') : t('暂停同步', 'Pause')}
														>
															{z.paused ? <Play size={15} /> : <Pause size={15} />}
														</button>
														<button
															class={[p.iconBtn, p.dangerBtn]}
															disabled={busyId.value === z.id}
															onClick={() => void removeZone(z)}
															title={t('删除域名', 'Delete domain')}
														>
															<Trash2 size={15} />
														</button>
													</div>
												</td>
											</tr>
										);
									})}
								</tbody>
							</table>
						</div>
					)}
				</div>

				{showCreate.value && (
					<div class={p.modalBackdrop} onClick={(e) => e.target === e.currentTarget && (showCreate.value = false)}>
						<form class={p.modalCard} onSubmit={submitCreate}>
							<div class={p.panelHeader}>
								<div>
									<h2>{t('添加权威域名 (Add a site)', 'Add a Domain')}</h2>
									<p class={p.subtitle}>
										{t(
											'创建后将自动分配 SOA/NS、注册到 NSD 节点（Catalog Zone 或 addzone），并立即可用。',
											'Creates SOA/NS records, registers the zone on NSD nodes, and starts serving immediately.',
										)}
									</p>
								</div>
								<button
									type="button"
									class={p.iconBtn}
									onClick={() => (showCreate.value = false)}
									aria-label="Close"
								>
									<X size={16} />
								</button>
							</div>
							<div class={p.panelBody}>
								<div class={p.formGrid}>
									<div class={p.field}>
										<label>{t('域名 (Domain Name) *', 'Domain Name *')}</label>
										<input
											required
											class={[p.input, p.mono]}
											placeholder="example.com"
											value={createForm.name}
											onInput={(e) => (createForm.name = (e.target as HTMLInputElement).value)}
										/>
									</div>
									<div class={p.field}>
										<label>{t('NSD Pattern 名称', 'NSD Pattern')}</label>
										<input
											class={[p.input, p.mono]}
											placeholder="default"
											value={createForm.pattern}
											onInput={(e) => (createForm.pattern = (e.target as HTMLInputElement).value)}
										/>
									</div>
									<div class={p.field}>
										<label>{t('CNAME 扁平化模式', 'CNAME Flattening')}</label>
										<select
											class={p.select}
											value={createForm.flattenMode}
											onChange={(e) => (createForm.flattenMode = (e.target as HTMLSelectElement).value)}
										>
											<option value="apex">{t('仅根域名扁平化 (apex · 推荐)', 'Flatten at apex (recommended)')}</option>
											<option value="all">{t('全部 CNAME 扁平化 (all)', 'Flatten all CNAMEs')}</option>
											<option value="disabled">{t('关闭扁平化 (disabled)', 'Disabled')}</option>
										</select>
									</div>
								</div>

								<div class={p.formGrid}>
									<div class={p.field}>
										<label>{t('Edge Proxy IPv4 代理池 (小黄云)', 'Edge Proxy IPv4 Pool (Orange Cloud)')}</label>
										<input
											class={[p.input, p.mono]}
											placeholder="198.51.100.77, 198.51.100.78"
											value={createForm.proxyIpv4Text}
											onInput={(e) => (createForm.proxyIpv4Text = (e.target as HTMLInputElement).value)}
										/>
									</div>
									<div class={p.field}>
										<label>{t('Edge Proxy IPv6 代理池 (可选)', 'Edge Proxy IPv6 Pool (Optional)')}</label>
										<input
											class={[p.input, p.mono]}
											placeholder="2001:db8::77"
											value={createForm.proxyIpv6Text}
											onInput={(e) => (createForm.proxyIpv6Text = (e.target as HTMLInputElement).value)}
										/>
									</div>
								</div>

								<div class={p.formGrid}>
									<div class={p.field}>
										<label>{t('主 NS 服务器 (可选)', 'Primary NS (Optional)')}</label>
										<input
											class={[p.input, p.mono]}
											placeholder="ns1.example.com"
											value={createForm.primaryNs}
											onInput={(e) => (createForm.primaryNs = (e.target as HTMLInputElement).value)}
										/>
									</div>
									<div class={p.field}>
										<label>{t('权威 NS 列表 (逗号分隔，可选)', 'Nameservers (comma-separated)')}</label>
										<input
											class={[p.input, p.mono]}
											placeholder="ns1.example.com, ns2.example.com"
											value={createForm.nameserversText}
											onInput={(e) => (createForm.nameserversText = (e.target as HTMLInputElement).value)}
										/>
									</div>
								</div>

								<div class={p.field}>
									<label>{t('初始 BIND Zone 记录 (可选，粘贴即导入)', 'Initial BIND Records (Optional)')}</label>
									<textarea
										class={p.textarea}
										placeholder="www IN A 203.0.113.10&#10;@ IN TXT &quot;v=spf1 ~all&quot;"
										value={createForm.bindContent}
										onInput={(e) => (createForm.bindContent = (e.target as HTMLTextAreaElement).value)}
									/>
								</div>

								<div style={{ display: 'flex', justifyContent: 'flex-end', gap: '8px' }}>
									<Button
										type="button"
										variant="outline"
										size="sm"
										onClick={() => (showCreate.value = false)}
										disabled={creating.value}
									>
										{t('取消', 'Cancel')}
									</Button>
									<Button type="submit" size="sm" loading={creating.value}>
										<Plus size={14} />
										{t('创建并同步到 NSD', 'Create & Sync')}
									</Button>
								</div>
							</div>
						</form>
					</div>
				)}
			</div>
		);
	},
});
