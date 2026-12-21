import { computed, defineComponent, onMounted, reactive, ref, watch } from 'vue';
import {
	CheckCircle2,
	Cookie,
	Copy,
	Edit3,
	FileUp,
	KeyRound,
	Play,
	Plus,
	RefreshCw,
	Server,
	Terminal,
	Trash2,
	X,
	XCircle,
} from '@lucide/vue';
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
	type CookieSecretState,
	type NodeInfo,
	type NodeZoneStatus,
	type TsigKey,
} from '@/lib/api';
import p from '@/styles/pages.module.scss';

export default defineComponent({
	name: 'ClusterPage',
	setup() {
		const showModal = ref(false);
		const savingNode = ref(false);
		const testingId = ref('');
		const selectedNodeId = ref('');
		const opsTab = ref<'zones' | 'tsig' | 'cookie'>('zones');

		const zoneStatuses = ref<NodeZoneStatus[]>([]);
		const tsigKeys = ref<TsigKey[]>([]);
		const cookieState = ref<CookieSecretState>();
		const opsLoading = ref(false);
		const controlOutput = ref('');

		const nodeForm = reactive({
			id: '',
			name: '',
			transport: 'tls',
			controlAddr: '127.0.0.1:8952',
			dnsAddr: '127.0.0.1:5353',
			metricsUrl: '',
			syncMode: 'primary',
			defaultPattern: 'default',
			serverCertPem: '',
			clientCertPem: '',
			clientKeyPem: '',
			tsigKeyName: '',
			tsigAlgorithm: 'hmac-sha256',
			tsigSecret: '',
			zonesDir: '',
			zonefileTemplate: '',
		});

		const tsigForm = reactive({
			name: '',
			secret: '',
			algorithm: 'hmac-sha256',
			zone: '',
		});

		const cookieSecretInput = ref('');

		const selectedNode = computed(() =>
			nodes.value.find((n) => n.id === selectedNodeId.value) || nodes.value[0],
		);

		watch(
			() => nodes.value.length,
			() => {
				if (!selectedNodeId.value && nodes.value.length > 0) {
					selectedNodeId.value = nodes.value[0].id;
				}
			},
			{ immediate: true },
		);

		async function loadSelectedOps() {
			const node = selectedNode.value;
			if (!node) return;
			opsLoading.value = true;
			try {
				if (opsTab.value === 'zones') {
					zoneStatuses.value = (await client.listNodeZoneStatuses({
						nodeId: node.id,
						zone: null,
						$select: SELECT.nodeZoneStatus,
					})) as unknown as NodeZoneStatus[];
				} else if (opsTab.value === 'tsig') {
					tsigKeys.value = (await client.listTsigKeys({
						nodeId: node.id,
						$select: SELECT.tsigKey,
					})) as unknown as TsigKey[];
				} else if (opsTab.value === 'cookie') {
					cookieState.value = (await client.listCookieSecrets({
						nodeId: node.id,
						$select: SELECT.cookieState,
					})) as unknown as CookieSecretState;
				}
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				opsLoading.value = false;
			}
		}

		onMounted(async () => {
			await refreshOverview();
			if (nodes.value.length > 0) {
				selectedNodeId.value = nodes.value[0].id;
				void loadSelectedOps();
			}
		});

		watch([selectedNodeId, opsTab], () => {
			if (selectedNodeId.value) void loadSelectedOps();
		});

		function openAddNode() {
			nodeForm.id = '';
			nodeForm.name = '';
			nodeForm.transport = 'tls';
			nodeForm.controlAddr = '127.0.0.1:8952';
			nodeForm.dnsAddr = '127.0.0.1:5353';
			nodeForm.metricsUrl = '';
			nodeForm.syncMode = 'primary';
			nodeForm.defaultPattern = 'default';
			nodeForm.serverCertPem = '';
			nodeForm.clientCertPem = '';
			nodeForm.clientKeyPem = '';
			nodeForm.tsigKeyName = '';
			nodeForm.tsigAlgorithm = 'hmac-sha256';
			nodeForm.tsigSecret = '';
			nodeForm.zonesDir = '';
			nodeForm.zonefileTemplate = '';
			showModal.value = true;
		}

		function openEditNode(n: NodeInfo) {
			nodeForm.id = n.id;
			nodeForm.name = n.name;
			nodeForm.transport = n.transport;
			nodeForm.controlAddr = n.controlAddr;
			nodeForm.dnsAddr = n.dnsAddr;
			nodeForm.metricsUrl = n.metricsUrl;
			nodeForm.syncMode = n.syncMode;
			nodeForm.defaultPattern = n.defaultPattern;
			nodeForm.serverCertPem = '';
			nodeForm.clientCertPem = '';
			nodeForm.clientKeyPem = '';
			nodeForm.tsigKeyName = n.tsigKeyName;
			nodeForm.tsigAlgorithm = n.tsigAlgorithm || 'hmac-sha256';
			nodeForm.tsigSecret = '';
			nodeForm.zonesDir = n.zonesDir;
			nodeForm.zonefileTemplate = n.zonefileTemplate;
			showModal.value = true;
		}

		async function readPemFile(e: Event, field: 'serverCertPem' | 'clientCertPem' | 'clientKeyPem') {
			const file = (e.target as HTMLInputElement).files?.[0];
			if (!file) return;
			nodeForm[field] = await file.text();
		}

		async function submitNode(e: Event) {
			e.preventDefault();
			savingNode.value = true;
			try {
				const saved = await client.saveNode({
					input: {
						id: nodeForm.id || null,
						name: nodeForm.name.trim(),
						transport: nodeForm.transport,
						controlAddr: nodeForm.controlAddr.trim(),
						dnsAddr: nodeForm.dnsAddr.trim() || null,
						metricsUrl: nodeForm.metricsUrl.trim() || null,
						syncMode: nodeForm.syncMode,
						defaultPattern: nodeForm.defaultPattern.trim() || null,
						serverCertPem: nodeForm.serverCertPem.trim() || null,
						clientCertPem: nodeForm.clientCertPem.trim() || null,
						clientKeyPem: nodeForm.clientKeyPem.trim() || null,
						tsigKeyName: nodeForm.tsigKeyName.trim() || null,
						tsigAlgorithm: nodeForm.tsigAlgorithm.trim() || null,
						tsigSecret: nodeForm.tsigSecret.trim() || null,
						zonesDir: nodeForm.zonesDir.trim() || null,
						zonefileTemplate: nodeForm.zonefileTemplate.trim() || null,
					},
					$select: SELECT.nodeInfo,
				});
				notify(t(`节点 ${saved.name} 已保存`, `Node ${saved.name} saved`));
				showModal.value = false;
				await refreshOverview();
				selectedNodeId.value = saved.id || '';
				void loadSelectedOps();
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				savingNode.value = false;
			}
		}

		async function testNodeConn(n: NodeInfo) {
			testingId.value = n.id;
			try {
				const res = await client.testNode({ id: n.id, $select: SELECT.nodeTest });
				if (res.ok) {
					notify(
						t(
							`${n.name} 连接成功 · ${res.nsdVersion} (PID ${String(res.serverPid)}, ${String(res.latencyMs)}ms)`,
							`${n.name} OK · ${res.nsdVersion} (PID ${String(res.serverPid)}, ${String(res.latencyMs)}ms)`,
						),
					);
				} else {
					notify(`${n.name}: ${res.message}`, true);
				}
				await refreshOverview();
				if (selectedNode.value?.id === n.id) void loadSelectedOps();
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				testingId.value = '';
			}
		}

		async function removeNode(n: NodeInfo) {
			if (!window.confirm(t(`确定移除 NSD 节点 ${n.name}？`, `Remove NSD node ${n.name}?`))) return;
			try {
				await client.deleteNode({ id: n.id });
				notify(t(`已移除节点 ${n.name}`, `Removed node ${n.name}`));
				if (selectedNodeId.value === n.id) selectedNodeId.value = '';
				await refreshOverview();
			} catch (err) {
				notify(errorMessage(err), true);
			}
		}

		async function runControl(cmd: string, args: string[] = []) {
			const node = selectedNode.value;
			if (!node) return;
			opsLoading.value = true;
			try {
				const res = await client.nodeControl({
					nodeId: node.id,
					command: cmd,
					args,
					$select: SELECT.controlResult,
				});
				controlOutput.value = `$ nsd-control ${[cmd, ...args].join(' ')}\n${res.output || res.error || 'ok'}`;
				if (!res.ok) {
					notify(res.error || 'Command failed', true);
				} else {
					notify(t(`已执行 ${cmd}`, `Executed ${cmd}`));
					void loadSelectedOps();
				}
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				opsLoading.value = false;
			}
		}

		async function submitTsig(action: 'add' | 'update' | 'assoc' | 'del', nameOverride?: string) {
			const node = selectedNode.value;
			if (!node) return;
			const keyName = (nameOverride || tsigForm.name).trim();
			if (!keyName) return;
			opsLoading.value = true;
			try {
				const res = await client.manageTsig({
					input: {
						nodeId: node.id,
						action,
						name: keyName,
						secret: tsigForm.secret.trim() || null,
						algorithm: tsigForm.algorithm || null,
						zone: tsigForm.zone.trim() || null,
					},
					$select: SELECT.controlResult,
				});
				if (!res.ok) {
					notify(res.error || 'TSIG operation failed', true);
				} else {
					notify(t(`TSIG ${action} (${keyName}) 成功`, `TSIG ${action} (${keyName}) succeeded`));
					void loadSelectedOps();
				}
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				opsLoading.value = false;
			}
		}

		async function runCookieAction(action: 'add' | 'activate' | 'drop') {
			const node = selectedNode.value;
			if (!node) return;
			opsLoading.value = true;
			try {
				const res = await client.manageCookie({
					nodeId: node.id,
					action,
					secret: action === 'add' ? cookieSecretInput.value.trim() || null : null,
					$select: SELECT.controlResult,
				});
				if (!res.ok) {
					notify(res.error || 'Cookie rotation failed', true);
				} else {
					notify(t(`DNS Cookie ${action} 执行成功`, `DNS Cookie ${action} succeeded`));
					cookieSecretInput.value = '';
					void loadSelectedOps();
				}
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				opsLoading.value = false;
			}
		}

		async function copySnippet(text: string) {
			try {
				await navigator.clipboard.writeText(text);
				notify(t('已复制 nsd.conf 片段', 'Copied nsd.conf snippet'));
			} catch {}
		}

		return () => {
			const node = selectedNode.value;
			const tsigSnippet = tsigForm.name.trim()
				? `key:\n\tname: "${tsigForm.name.trim()}"\n\talgorithm: ${tsigForm.algorithm}\n\tsecret: "${tsigForm.secret.trim() || '<base64-secret>'}"`
				: '';

			return (
				<div class={p.page}>
					<div class={p.pageHeader}>
						<div>
							<h1>{t('NSD 节点与协议运维', 'NSD Cluster & Protocol Ops')}</h1>
							<p class={p.subtitle}>
								{t(
									'原生 NSDCT1 TLS 1.3 mTLS / Unix Socket 远程控制 · Hidden Primary AXFR/IXFR + TSIG + DNS Cookie 轮换。',
									'Native NSDCT1 TLS 1.3 mTLS / Unix Socket control · Hidden Primary AXFR/IXFR + TSIG + DNS Cookie rotation.',
								)}
							</p>
						</div>
						<div class={p.headerActions}>
							<Button variant="outline" size="sm" onClick={() => void refreshOverview()}>
								<RefreshCw size={14} />
								{t('刷新', 'Refresh')}
							</Button>
							<Button size="sm" onClick={openAddNode}>
								<Plus size={14} />
								{t('添加 NSD 节点', 'Add NSD Node')}
							</Button>
						</div>
					</div>

					{systemInfo.value && (
						<div class={p.kpiGrid}>
							<div class={p.kpiCard}>
								<span>{t('控制平面版本', 'Panel Version')}</span>
								<strong class={p.mono} style={{ fontSize: '18px' }}>
									{systemInfo.value.version}
								</strong>
							</div>
							<div class={p.kpiCard}>
								<span>{t('默认同步驱动', 'Sync Driver')}</span>
								<strong class={p.mono} style={{ fontSize: '18px' }}>
									{systemInfo.value.syncDriver}
								</strong>
							</div>
							<div class={p.kpiCard}>
								<span>Hidden Primary</span>
								<strong class={p.mono} style={{ fontSize: '16px' }}>
									{systemInfo.value.primaryListenAddr || '-'}
								</strong>
							</div>
							<div class={p.kpiCard}>
								<span>Catalog Zone v2</span>
								<strong class={p.mono} style={{ fontSize: '16px' }}>
									{systemInfo.value.catalogZone || '-'}
								</strong>
							</div>
						</div>
					)}

					<div class={p.panel}>
						<div class={p.panelHeader}>
							<h2>{t('已接入的 NSD 节点', 'Registered NSD Nodes')}</h2>
						</div>
						{nodes.value.length === 0 ? (
							<div class={p.emptyState}>
								<Server size={36} />
								<h3>{t('尚未接入 NSD 节点', 'No NSD nodes connected')}</h3>
								<p>
									{t(
										'粘贴 nsd_server.pem / nsd_control.pem / nsd_control.key（或指定 Unix Socket）即可零依赖纳管 NSD 集群。',
										'Add an NSD node with TLS 1.3 mTLS certs or a local Unix domain socket.',
									)}
								</p>
								<Button size="sm" onClick={openAddNode}>
									<Plus size={14} />
									{t('添加首个 NSD 节点', 'Add first NSD node')}
								</Button>
							</div>
						) : (
							<div class={p.tableWrap}>
								<table class={p.table}>
									<thead>
										<tr>
											<th>{t('节点名称', 'Node')}</th>
											<th>{t('传输与控制地址', 'Control Endpoint')}</th>
											<th>{t('同步模式 / 权威地址', 'Sync Mode / DNS')}</th>
											<th>{t('健康与版本', 'Health & Version')}</th>
											<th style={{ textAlign: 'right' }}>{t('操作', 'Actions')}</th>
										</tr>
									</thead>
									<tbody>
										{nodes.value.map((n) => (
											<tr
												key={n.id}
												style={{
													background: selectedNode.value?.id === n.id ? 'var(--cf-accent-soft)' : undefined,
												}}
											>
												<td>
													<button
														type="button"
														style={{ fontWeight: 650, color: 'var(--cf-accent)', textAlign: 'left' }}
														onClick={() => (selectedNodeId.value = n.id)}
													>
														{n.name}
													</button>
													<div style={{ fontSize: '11.5px', color: 'var(--cf-muted)' }}>
														pattern: <span class={p.mono}>{n.defaultPattern || 'default'}</span>
													</div>
												</td>
												<td class={p.mono}>
													<span class={p.typeBadge} style={{ marginRight: '6px' }}>
														{n.transport.toUpperCase()}
													</span>
													{n.controlAddr}
												</td>
												<td class={p.mono}>
													<div>{n.syncMode}</div>
													<div style={{ fontSize: '11.5px', color: 'var(--cf-muted)' }}>{n.dnsAddr || '-'}</div>
												</td>
												<td>
													{n.healthy ? (
														<span class={p.pillOk}>
															<CheckCircle2 size={12} />
															{n.nsdVersion || 'ONLINE'} · {String(n.zoneCount)} zones
														</span>
													) : (
														<span class={p.pillErr} title={n.lastError}>
															<XCircle size={12} />
															{n.lastError ? t('连接异常', 'Error') : t('未检测', 'Unknown')}
														</span>
													)}
												</td>
												<td>
													<div class={p.inlineActions}>
														<Button
															variant="outline"
															size="xs"
															loading={testingId.value === n.id}
															onClick={() => void testNodeConn(n)}
														>
															<Play size={12} />
															{t('测试连接', 'Test')}
														</Button>
														<button class={p.iconBtn} onClick={() => openEditNode(n)} title={t('编辑', 'Edit')}>
															<Edit3 size={15} />
														</button>
														<button
															class={[p.iconBtn, p.dangerBtn]}
															onClick={() => void removeNode(n)}
															title={t('删除', 'Delete')}
														>
															<Trash2 size={15} />
														</button>
													</div>
												</td>
											</tr>
										))}
									</tbody>
								</table>
							</div>
						)}
					</div>

					{/* Selected Node Live Ops */}
					{node && (
						<div class={p.panel}>
							<div class={p.panelHeader}>
								<div style={{ display: 'flex', alignItems: 'center', gap: '8px', flexWrap: 'wrap' }}>
									<Terminal size={17} />
									<h2>{t(`节点实时运维 · ${node.name}`, `Live Node Operations · ${node.name}`)}</h2>
								</div>
								<div style={{ display: 'flex', gap: '6px', flexWrap: 'wrap' }}>
									<Button
										variant={opsTab.value === 'zones' ? 'default' : 'outline'}
										size="xs"
										onClick={() => (opsTab.value = 'zones')}
									>
										{t('权威区状态 (zonestatus)', 'Zones (zonestatus)')}
									</Button>
									<Button
										variant={opsTab.value === 'tsig' ? 'default' : 'outline'}
										size="xs"
										onClick={() => (opsTab.value = 'tsig')}
									>
										<KeyRound size={13} />
										TSIG
									</Button>
									<Button
										variant={opsTab.value === 'cookie' ? 'default' : 'outline'}
										size="xs"
										onClick={() => (opsTab.value = 'cookie')}
									>
										<Cookie size={13} />
										DNS Cookies
									</Button>
								</div>
							</div>

							{opsTab.value === 'zones' && (
								<div class={p.panelBody}>
									<div style={{ display: 'flex', gap: '6px', flexWrap: 'wrap' }}>
										{['status', 'reconfig', 'reload', 'notify', 'force_transfer', 'write', 'log_reopen'].map((cmd) => (
											<Button
												key={cmd}
												variant="outline"
												size="xs"
												disabled={opsLoading.value}
												onClick={() => void runControl(cmd)}
											>
												{cmd}
											</Button>
										))}
									</div>

									{controlOutput.value && (
										<pre class={p.codeBox} style={{ whiteSpace: 'pre-wrap', display: 'block' }}>
											{controlOutput.value}
										</pre>
									)}

									<div class={p.tableWrap}>
										<table class={p.table}>
											<thead>
												<tr>
													<th>Zone</th>
													<th>Pattern</th>
													<th>State</th>
													<th>Served Serial</th>
													<th>Commit Serial</th>
													<th>Catalog</th>
												</tr>
											</thead>
											<tbody>
												{zoneStatuses.value.length === 0 ? (
													<tr>
														<td colspan={6} style={{ textAlign: 'center', color: 'var(--cf-muted)', padding: '18px' }}>
															{t('节点当前无已加载 Zone', 'No zones loaded on this node')}
														</td>
													</tr>
												) : (
													zoneStatuses.value.map((zs) => (
														<tr key={zs.zone}>
															<td class={p.mono} style={{ fontWeight: 600 }}>
																{zs.zone}
															</td>
															<td class={p.mono}>{zs.pattern || '-'}</td>
															<td>
																<span class={zs.state === 'ok' || zs.state === 'master' ? p.pillOk : p.pillWarn}>
																	{zs.state || 'ok'}
																</span>
															</td>
															<td class={p.mono}>{String(zs.servedSerial)}</td>
															<td class={p.mono}>{String(zs.commitSerial)}</td>
															<td class={p.mono}>{zs.catalogRole || '-'}</td>
														</tr>
													))
												)}
											</tbody>
										</table>
									</div>
								</div>
							)}

							{opsTab.value === 'tsig' && (
								<div class={p.panelBody}>
									<div class={p.formGrid}>
										<div class={p.field}>
											<label>{t('TSIG 密钥名称', 'Key Name')}</label>
											<input
												class={[p.input, p.mono]}
												placeholder="xfr-key"
												value={tsigForm.name}
												onInput={(e) => (tsigForm.name = (e.target as HTMLInputElement).value)}
											/>
										</div>
										<div class={p.field}>
											<label>{t('算法', 'Algorithm')}</label>
											<select
												class={p.select}
												value={tsigForm.algorithm}
												onChange={(e) => (tsigForm.algorithm = (e.target as HTMLSelectElement).value)}
											>
												<option value="hmac-sha256">hmac-sha256</option>
												<option value="hmac-sha512">hmac-sha512</option>
												<option value="hmac-sha1">hmac-sha1</option>
											</select>
										</div>
										<div class={p.field}>
											<label>{t('Base64 密钥', 'Base64 Secret')}</label>
											<input
												class={[p.input, p.mono]}
												placeholder="base64=="
												value={tsigForm.secret}
												onInput={(e) => (tsigForm.secret = (e.target as HTMLInputElement).value)}
											/>
										</div>
										<div style={{ display: 'flex', gap: '6px' }}>
											<Button size="sm" disabled={opsLoading.value} onClick={() => void submitTsig('add')}>
												{t('添加运行时 TSIG', 'Add TSIG')}
											</Button>
											<Button variant="outline" size="sm" disabled={opsLoading.value} onClick={() => void submitTsig('update')}>
												{t('更新', 'Update')}
											</Button>
										</div>
									</div>

									{tsigSnippet && (
										<div class={p.codeBox}>
											<pre style={{ margin: 0 }}>{tsigSnippet}</pre>
											<Button variant="outline" size="xs" onClick={() => void copySnippet(tsigSnippet)}>
												<Copy size={13} />
												{t('复制持久化配置', 'Copy nsd.conf')}
											</Button>
										</div>
									)}

									<div class={p.tableWrap}>
										<table class={p.table}>
											<thead>
												<tr>
													<th>{t('名称', 'Name')}</th>
													<th>{t('算法', 'Algorithm')}</th>
													<th>Secret</th>
													<th style={{ textAlign: 'right' }}>{t('操作', 'Action')}</th>
												</tr>
											</thead>
											<tbody>
												{tsigKeys.value.length === 0 ? (
													<tr>
														<td colspan={4} style={{ textAlign: 'center', color: 'var(--cf-muted)', padding: '16px' }}>
															{t('当前节点无运行时 TSIG 密钥', 'No runtime TSIG keys')}
														</td>
													</tr>
												) : (
													tsigKeys.value.map((k) => (
														<tr key={k.name}>
															<td class={p.mono}>{k.name}</td>
															<td class={p.mono}>{k.algorithm}</td>
															<td class={p.mono}>{k.secret}</td>
															<td style={{ textAlign: 'right' }}>
																<Button
																	variant="outline"
																	size="xs"
																	onClick={() => void submitTsig('del', k.name)}
																>
																	<Trash2 size={12} />
																	{t('删除', 'Delete')}
																</Button>
															</td>
														</tr>
													))
												)}
											</tbody>
										</table>
									</div>
								</div>
							)}

							{opsTab.value === 'cookie' && (
								<div class={p.panelBody}>
									<div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap', alignItems: 'center' }}>
										<input
											class={[p.input, p.mono]}
											style={{ maxWidth: '340px' }}
											placeholder={t('32 位十六进制 Secret（留空自动随机生成）', '32-hex secret (leave blank to auto-generate)')}
											value={cookieSecretInput.value}
											onInput={(e) => (cookieSecretInput.value = (e.target as HTMLInputElement).value)}
										/>
										<Button size="sm" disabled={opsLoading.value} onClick={() => void runCookieAction('add')}>
											{t('1. 添加 Staging Secret', '1. Add Staging')}
										</Button>
										<Button variant="outline" size="sm" disabled={opsLoading.value} onClick={() => void runCookieAction('activate')}>
											{t('2. 激活 Staging', '2. Activate Staging')}
										</Button>
										<Button variant="outline" size="sm" disabled={opsLoading.value} onClick={() => void runCookieAction('drop')}>
											{t('3. 清理旧 Staging', '3. Drop Staging')}
										</Button>
									</div>

									<div class={p.tableWrap}>
										<table class={p.table}>
											<thead>
												<tr>
													<th>{t('状态', 'Status')}</th>
													<th>Secret (Hex)</th>
													<th>{t('来源', 'Source')}</th>
												</tr>
											</thead>
											<tbody>
												{(cookieState.value?.secrets ?? []).length === 0 ? (
													<tr>
														<td colspan={3} style={{ textAlign: 'center', color: 'var(--cf-muted)', padding: '16px' }}>
															{t('暂无 Cookie Secret', 'No DNS cookie secrets')}
														</td>
													</tr>
												) : (
													cookieState.value!.secrets.map((sec, idx) => (
														<tr key={idx}>
															<td>
																<span class={sec.status === 'active' ? p.pillOk : p.pillWarn}>
																	{sec.status.toUpperCase()}
																</span>
															</td>
															<td class={p.mono}>{sec.secret}</td>
															<td class={p.mono}>{cookieState.value?.source || 'runtime'}</td>
														</tr>
													))
												)}
											</tbody>
										</table>
									</div>
								</div>
							)}
						</div>
					)}

					{/* Add / Edit Node Modal */}
					{showModal.value && (
						<div class={p.modalBackdrop} onClick={(e) => e.target === e.currentTarget && (showModal.value = false)}>
							<form class={p.modalCard} onSubmit={submitNode}>
								<div class={p.panelHeader}>
									<div>
										<h2>{nodeForm.id ? t('编辑 NSD 节点', 'Edit NSD Node') : t('添加 NSD 节点', 'Add NSD Node')}</h2>
										<p class={p.subtitle}>
											{t(
												'支持 TLS 1.3 mTLS 双向认证（兼容 X.509 v1 无 SAN 与 DNS:nsd 证书）及本地 Unix Socket。',
												'Supports TLS 1.3 mTLS (including X.509 v1 and DNS:nsd certs) or local Unix Socket.',
											)}
										</p>
									</div>
									<button type="button" class={p.iconBtn} onClick={() => (showModal.value = false)}>
										<X size={16} />
									</button>
								</div>

								<div class={p.panelBody}>
									<div class={p.formGrid}>
										<div class={p.field}>
											<label>{t('节点名称 *', 'Node Name *')}</label>
											<input
												required
												class={p.input}
												placeholder="nsd-edge-01"
												value={nodeForm.name}
												onInput={(e) => (nodeForm.name = (e.target as HTMLInputElement).value)}
											/>
										</div>
										<div class={p.field}>
											<label>{t('控制传输协议', 'Transport')}</label>
											<select
												class={p.select}
												value={nodeForm.transport}
												onChange={(e) => (nodeForm.transport = (e.target as HTMLSelectElement).value)}
											>
												<option value="tls">TLS 1.3 mTLS (TCP)</option>
												<option value="unix">Unix Domain Socket</option>
											</select>
										</div>
										<div class={p.field}>
											<label>{t('同步模式', 'Sync Mode')}</label>
											<select
												class={p.select}
												value={nodeForm.syncMode}
												onChange={(e) => (nodeForm.syncMode = (e.target as HTMLSelectElement).value)}
											>
												<option value="primary">Hidden Primary (AXFR/IXFR + NOTIFY)</option>
												<option value="zonefile">Zonefile + nsd-control reload</option>
											</select>
										</div>
									</div>

									<div class={p.formGrid}>
										<div class={p.field}>
											<label>
												{nodeForm.transport === 'unix'
													? t('Unix Socket 路径 *', 'Unix Socket Path *')
													: t('控制端口地址 (host:port) *', 'Control Addr (host:port) *')}
											</label>
											<input
												required
												class={[p.input, p.mono]}
												placeholder={nodeForm.transport === 'unix' ? '/var/run/nsd-control.sock' : '127.0.0.1:8952'}
												value={nodeForm.controlAddr}
												onInput={(e) => (nodeForm.controlAddr = (e.target as HTMLInputElement).value)}
											/>
										</div>
										<div class={p.field}>
											<label>{t('权威 DNS 地址 (用于 dig 拨测)', 'Authoritative DNS Addr (for dig)')}</label>
											<input
												class={[p.input, p.mono]}
												placeholder="127.0.0.1:5353"
												value={nodeForm.dnsAddr}
												onInput={(e) => (nodeForm.dnsAddr = (e.target as HTMLInputElement).value)}
											/>
										</div>
										<div class={p.field}>
											<label>{t('默认 Pattern', 'Default Pattern')}</label>
											<input
												class={[p.input, p.mono]}
												placeholder="default"
												value={nodeForm.defaultPattern}
												onInput={(e) => (nodeForm.defaultPattern = (e.target as HTMLInputElement).value)}
											/>
										</div>
									</div>

									{nodeForm.transport === 'tls' && (
										<>
											<div class={p.field}>
												<label style={{ display: 'flex', justifyContent: 'space-between' }}>
													<span>nsd_server.pem (Server Cert)</span>
													<label style={{ color: 'var(--cf-accent)', cursor: 'pointer', display: 'inline-flex', gap: '4px', alignItems: 'center' }}>
														<FileUp size={13} />
														{t('导入文件', 'Upload')}
														<input type="file" style={{ display: 'none' }} onChange={(e) => void readPemFile(e, 'serverCertPem')} />
													</label>
												</label>
												<textarea
													class={p.textarea}
													style={{ minHeight: '64px' }}
													placeholder="-----BEGIN CERTIFICATE-----"
													value={nodeForm.serverCertPem}
													onInput={(e) => (nodeForm.serverCertPem = (e.target as HTMLTextAreaElement).value)}
												/>
											</div>
											<div class={p.field}>
												<label style={{ display: 'flex', justifyContent: 'space-between' }}>
													<span>nsd_control.pem (Client Cert)</span>
													<label style={{ color: 'var(--cf-accent)', cursor: 'pointer', display: 'inline-flex', gap: '4px', alignItems: 'center' }}>
														<FileUp size={13} />
														{t('导入文件', 'Upload')}
														<input type="file" style={{ display: 'none' }} onChange={(e) => void readPemFile(e, 'clientCertPem')} />
													</label>
												</label>
												<textarea
													class={p.textarea}
													style={{ minHeight: '64px' }}
													placeholder="-----BEGIN CERTIFICATE-----"
													value={nodeForm.clientCertPem}
													onInput={(e) => (nodeForm.clientCertPem = (e.target as HTMLTextAreaElement).value)}
												/>
											</div>
											<div class={p.field}>
												<label style={{ display: 'flex', justifyContent: 'space-between' }}>
													<span>nsd_control.key (Client Private Key)</span>
													<label style={{ color: 'var(--cf-accent)', cursor: 'pointer', display: 'inline-flex', gap: '4px', alignItems: 'center' }}>
														<FileUp size={13} />
														{t('导入文件', 'Upload')}
														<input type="file" style={{ display: 'none' }} onChange={(e) => void readPemFile(e, 'clientKeyPem')} />
													</label>
												</label>
												<textarea
													class={p.textarea}
													style={{ minHeight: '64px' }}
													placeholder="-----BEGIN PRIVATE KEY-----"
													value={nodeForm.clientKeyPem}
													onInput={(e) => (nodeForm.clientKeyPem = (e.target as HTMLTextAreaElement).value)}
												/>
											</div>
										</>
									)}

									{nodeForm.syncMode === 'primary' && (
										<div class={p.formGrid}>
											<div class={p.field}>
												<label>{t('AXFR/NOTIFY TSIG 密钥名 (可选)', 'AXFR/NOTIFY TSIG Key (Optional)')}</label>
												<input
													class={[p.input, p.mono]}
													placeholder="sync-key"
													value={nodeForm.tsigKeyName}
													onInput={(e) => (nodeForm.tsigKeyName = (e.target as HTMLInputElement).value)}
												/>
											</div>
											<div class={p.field}>
												<label>{t('TSIG 算法', 'TSIG Algorithm')}</label>
												<select
													class={p.select}
													value={nodeForm.tsigAlgorithm}
													onChange={(e) => (nodeForm.tsigAlgorithm = (e.target as HTMLSelectElement).value)}
												>
													<option value="hmac-sha256">hmac-sha256</option>
													<option value="hmac-sha512">hmac-sha512</option>
													<option value="hmac-sha1">hmac-sha1</option>
												</select>
											</div>
											<div class={p.field}>
												<label>{t('TSIG Base64 密钥 (可选)', 'TSIG Base64 Secret (Optional)')}</label>
												<input
													class={[p.input, p.mono]}
													placeholder="base64=="
													value={nodeForm.tsigSecret}
													onInput={(e) => (nodeForm.tsigSecret = (e.target as HTMLInputElement).value)}
												/>
											</div>
										</div>
									)}

									{nodeForm.syncMode === 'zonefile' && (
										<div class={p.formGrid}>
											<div class={p.field}>
												<label>Zones Directory</label>
												<input
													class={[p.input, p.mono]}
													placeholder="/var/nsd/zones"
													value={nodeForm.zonesDir}
													onInput={(e) => (nodeForm.zonesDir = (e.target as HTMLInputElement).value)}
												/>
											</div>
											<div class={p.field}>
												<label>Zonefile Template</label>
												<input
													class={[p.input, p.mono]}
													placeholder="%s.zone"
													value={nodeForm.zonefileTemplate}
													onInput={(e) => (nodeForm.zonefileTemplate = (e.target as HTMLInputElement).value)}
												/>
											</div>
										</div>
									)}

									<div style={{ display: 'flex', justifyContent: 'flex-end', gap: '8px' }}>
										<Button
											type="button"
											variant="outline"
											size="sm"
											onClick={() => (showModal.value = false)}
											disabled={savingNode.value}
										>
											{t('取消', 'Cancel')}
										</Button>
										<Button type="submit" size="sm" loading={savingNode.value}>
											{t('保存节点', 'Save Node')}
										</Button>
									</div>
								</div>
							</form>
						</div>
					)}
				</div>
			);
		};
	},
});
