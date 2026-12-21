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
				notify(t(`域名 ${created.name} 已创建并生效`, `Domain ${created.name} created`));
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
				const st =
					report.syncStatus === 'synced'
						? t('已同步', 'Synced')
						: report.syncStatus === 'failed'
							? t('同步失败', 'Failed')
							: t('同步中', 'Syncing');
				notify(
					t(
						`${z.name} ${st}（版本 ${String(report.serial)}）`,
						`${z.name} ${st} (Serial ${String(report.serial)})`,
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
						? t(`已暂停 ${z.name} 的解析同步`, `Paused syncing for ${z.name}`)
						: t(`已恢复 ${z.name} 的解析同步`, `Resumed syncing for ${z.name}`),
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
						`确定要删除域名 ${z.name} 吗？删除后将停止该域名的 DNS 解析服务。`,
						`Delete domain ${z.name}? This will stop serving DNS for this domain.`,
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
						<h1>{t('域名列表', 'Domains')}</h1>
						<p class={p.subtitle}>
							{t(
								'集中管理域名的 DNS 解析记录、代理转发、DNSSEC 安全签名与访问流量统计。',
								'Manage DNS records, proxy routing, DNSSEC signing, and traffic analytics for your domains.',
							)}
						</p>
					</div>
					<div class={p.headerActions}>
						<RouterLink to="/cluster">
							<Button variant="outline" size="sm">
								<Server size={14} />
								{t('服务器节点', 'DNS Servers')}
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
						<span>{t('托管域名', 'Domains')}</span>
						<strong>{zones.value.length}</strong>
						<small>{t('已添加的解析域名', 'Managed domains')}</small>
					</div>
					<div class={p.kpiCard}>
						<span>{t('DNS 记录', 'DNS Records')}</span>
						<strong>{String(systemInfo.value?.recordCount ?? 0)}</strong>
						<small>{t('支持常见及高级解析记录类型', 'A, AAAA, CNAME, MX, TXT, SRV, CAA…')}</small>
					</div>
					<div class={p.kpiCard}>
						<span>{t('已开启代理', 'Proxied Records')}</span>
						<strong style={{ color: 'var(--cf-orange)' }}>{totalProxied.value}</strong>
						<small>{t('通过代理地址池转发流量', 'Routed via proxy IP pool')}</small>
					</div>
					<div class={p.kpiCard}>
						<span>{t('在线服务器', 'Online Servers')}</span>
						<strong>
							{healthyNodes.value} / {nodes.value.length}
						</strong>
						<small>
							{nodes.value.length > 0
								? t('DNS 解析节点在线状态', 'DNS server health')
								: t('请先连接至少一台服务器', 'Connect a server to start')}
						</small>
					</div>
				</div>

				<div class={p.panel}>
					<div class={p.toolbar}>
						<div class={p.searchWrap}>
							<Search size={15} />
							<input
								placeholder={t('搜索域名…', 'Search domains…')}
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
							<h3>{t('尚未添加域名', 'No domains yet')}</h3>
							<p>
								{nodes.value.length === 0
									? t(
											'建议先前往「服务器节点」连接您的 DNS 服务器，再添加首个域名。',
											'Connect a DNS server first, then add your first domain.',
										)
									: t('点击下方按钮添加您的第一个域名，支持粘贴 BIND 文件一键导入。', 'Add your first domain with optional BIND file import.')}
							</p>
							<div style={{ display: 'flex', gap: '8px', marginTop: '6px' }}>
								{nodes.value.length === 0 && (
									<RouterLink to="/cluster">
										<Button variant="outline" size="sm">
											<Server size={14} />
											{t('连接服务器', 'Connect Server')}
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
										<th>{t('状态', 'Status')}</th>
										<th>{t('当前版本', 'Serial')}</th>
										<th>{t('记录 / 代理', 'Records / Proxied')}</th>
										<th>DNSSEC</th>
										<th>{t('CNAME 扁平化', 'Flattening')}</th>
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
										const statusText =
											z.syncStatus === 'synced'
												? t('已生效', 'Active')
												: z.syncStatus === 'failed'
													? t('同步异常', 'Error')
													: t('同步中', 'Syncing');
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
												</td>
												<td>
													<span class={pillClass}>
														{statusText} · {String(z.syncedNodes)}/{String(z.totalNodes)}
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
															title={t('立即同步', 'Sync now')}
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
									<h2>{t('添加域名', 'Add a Domain')}</h2>
									<p class={p.subtitle}>
										{t(
											'输入域名即可开始管理解析记录，也可以直接粘贴现有 BIND 文件一键导入。',
											'Enter a domain to start managing DNS records, or paste an existing BIND zone file to import.',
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
										<label>{t('域名 *', 'Domain Name *')}</label>
										<input
											required
											class={[p.input, p.mono]}
											placeholder="example.com"
											value={createForm.name}
											onInput={(e) => (createForm.name = (e.target as HTMLInputElement).value)}
										/>
									</div>
									<div class={p.field}>
										<label>{t('服务器分组 (可选)', 'Server Group (Optional)')}</label>
										<input
											class={[p.input, p.mono]}
											placeholder="default"
											value={createForm.pattern}
											onInput={(e) => (createForm.pattern = (e.target as HTMLInputElement).value)}
										/>
									</div>
									<div class={p.field}>
										<label>{t('CNAME 扁平化', 'CNAME Flattening')}</label>
										<select
											class={p.select}
											value={createForm.flattenMode}
											onChange={(e) => (createForm.flattenMode = (e.target as HTMLSelectElement).value)}
										>
											<option value="apex">{t('仅根域名扁平化 (推荐)', 'Flatten at apex (recommended)')}</option>
											<option value="all">{t('全部 CNAME 扁平化', 'Flatten all CNAMEs')}</option>
											<option value="disabled">{t('关闭', 'Disabled')}</option>
										</select>
									</div>
								</div>

								<div class={p.formGrid}>
									<div class={p.field}>
										<label>{t('代理 IPv4 地址池 (开启代理时返回)', 'Proxy IPv4 Pool (for Proxied records)')}</label>
										<input
											class={[p.input, p.mono]}
											placeholder="198.51.100.77, 198.51.100.78"
											value={createForm.proxyIpv4Text}
											onInput={(e) => (createForm.proxyIpv4Text = (e.target as HTMLInputElement).value)}
										/>
									</div>
									<div class={p.field}>
										<label>{t('代理 IPv6 地址池 (可选)', 'Proxy IPv6 Pool (Optional)')}</label>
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
										<label>{t('主名称服务器 (可选)', 'Primary Nameserver (Optional)')}</label>
										<input
											class={[p.input, p.mono]}
											placeholder="ns1.example.com"
											value={createForm.primaryNs}
											onInput={(e) => (createForm.primaryNs = (e.target as HTMLInputElement).value)}
										/>
									</div>
									<div class={p.field}>
										<label>{t('名称服务器列表 (逗号分隔，可选)', 'Nameservers (comma-separated)')}</label>
										<input
											class={[p.input, p.mono]}
											placeholder="ns1.example.com, ns2.example.com"
											value={createForm.nameserversText}
											onInput={(e) => (createForm.nameserversText = (e.target as HTMLInputElement).value)}
										/>
									</div>
								</div>

								<div class={p.field}>
									<label>{t('初始 BIND 记录 (可选，粘贴即导入)', 'Initial BIND Records (Optional)')}</label>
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
										{t('创建域名', 'Create Domain')}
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
