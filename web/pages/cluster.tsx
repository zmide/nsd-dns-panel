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
import { Input } from '@/components/ui/input';
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select';
import { Textarea } from '@/components/ui/textarea';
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
		const syncingAllId = ref('');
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

		async function syncAllZones(n: NodeInfo) {
			syncingAllId.value = n.id;
			try {
				const res = await client.syncAllZonesToNode({ nodeId: n.id, $select: SELECT.controlResult });
				if (!res.ok) {
					notify(res.error || t('批量同步失败', 'Bulk sync failed'), true);
				} else {
					notify(t(`${n.name}：${res.output || '已同步全部域名'}`, `${n.name}: ${res.output || 'Synced all domains'}`));
				}
				await refreshOverview();
				if (selectedNode.value?.id === n.id) void loadSelectedOps();
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				syncingAllId.value = '';
			}
		}

		async function changeVerbosity(level: number) {
			const node = selectedNode.value;
			if (!node) return;
			opsLoading.value = true;
			try {
				const res = await client.setNodeVerbosity({
					nodeId: node.id,
					level: BigInt(level),
					$select: SELECT.controlResult,
				});
				if (!res.ok) {
					notify(res.error || t('设置日志级别失败', 'Failed to update log level'), true);
				} else {
					notify(t(`已将 ${node.name} 日志级别调整为 ${level}`, `Log level set to ${level} on ${node.name}`));
					await refreshOverview();
				}
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				opsLoading.value = false;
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

		const quickActions = [
			{ cmd: 'status', label: () => t('检查状态', 'Status') },
			{ cmd: 'reconfig', label: () => t('重载配置', 'Reconfig') },
			{ cmd: 'reload', label: () => t('重载区域', 'Reload Zones') },
			{ cmd: 'notify', label: () => t('通知从节点', 'Send Notify') },
			{ cmd: 'force_transfer', label: () => t('强制同步', 'Force Transfer') },
			{ cmd: 'write', label: () => t('持久化写盘', 'Write Disk') },
			{ cmd: 'log_reopen', label: () => t('重开日志', 'Reopen Logs') },
		];

		return () => {
			const node = selectedNode.value;
			const tsigSnippet = tsigForm.name.trim()
				? `key:\n\tname: "${tsigForm.name.trim()}"\n\talgorithm: ${tsigForm.algorithm}\n\tsecret: "${tsigForm.secret.trim() || '<base64-secret>'}"`
				: '';

			return (
				<div class={p.page}>
					<div class={p.pageHeader}>
						<div>
							<h1>{t('服务器节点', 'DNS Servers')}</h1>
							<p class={p.subtitle}>
								{t(
									'连接并管理您的 NSD 解析服务器，查看在线状态、已加载域名以及传输与 Cookie 安全密钥。',
									'Connect and manage your NSD servers, inspect loaded domains, and manage transfer and cookie keys.',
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
								{t('连接服务器', 'Add Server')}
							</Button>
						</div>
					</div>

					<div class={p.panel}>
						<div class={p.panelHeader}>
							<h2>{t('已连接的服务器', 'Connected Servers')}</h2>
						</div>
						{nodes.value.length === 0 ? (
							<div class={p.emptyState}>
								<Server size={36} />
								<h3>{t('尚未连接服务器', 'No servers connected')}</h3>
								<p>
									{t(
										'填入 NSD 控制地址与认证证书（或本机 Socket 路径）即可开始管理域名解析。',
										'Add an NSD server with its control address and certificates (or a local socket path).',
									)}
								</p>
								<Button size="sm" onClick={openAddNode}>
									<Plus size={14} />
									{t('连接首台服务器', 'Add First Server')}
								</Button>
							</div>
						) : (
							<div class={p.tableWrap}>
								<table class={p.table}>
									<thead>
										<tr>
											<th>{t('服务器名称', 'Server')}</th>
											<th>{t('控制地址', 'Control Address')}</th>
											<th>{t('同步方式 / DNS 地址', 'Sync Mode / DNS')}</th>
											<th>{t('状态', 'Status')}</th>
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
													{n.defaultPattern && n.defaultPattern !== 'default' && (
														<div style={{ fontSize: '11.5px', color: 'var(--cf-muted)' }}>
															{t('分组', 'Group')}: <span class={p.mono}>{n.defaultPattern}</span>
														</div>
													)}
												</td>
												<td class={p.mono}>
													<span class={p.typeBadge} style={{ marginRight: '6px' }}>
														{n.transport.toUpperCase()}
													</span>
													{n.controlAddr}
												</td>
												<td class={p.mono}>
													<div>{n.syncMode === 'zonefile' ? t('本地文件', 'Zonefile') : t('主从同步', 'Primary Sync')}</div>
													<div style={{ fontSize: '11.5px', color: 'var(--cf-muted)' }}>{n.dnsAddr || '-'}</div>
												</td>
												<td>
													{n.healthy ? (
														<span class={p.pillOk}>
															<CheckCircle2 size={12} />
															{n.nsdVersion || 'ONLINE'} · {String(n.zoneCount)} {t('个域名', 'zones')}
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
															loading={syncingAllId.value === n.id}
															onClick={() => void syncAllZones(n)}
														>
															<RefreshCw size={12} />
															{t('同步全部域名', 'Sync All')}
														</Button>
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
									<h2>{t(`服务器管理 · ${node.name}`, `Server Tools · ${node.name}`)}</h2>
								</div>
								<div style={{ display: 'flex', gap: '6px', flexWrap: 'wrap' }}>
									<Button
										variant={opsTab.value === 'zones' ? 'default' : 'outline'}
										size="xs"
										onClick={() => (opsTab.value = 'zones')}
									>
										{t('已加载域名', 'Loaded Domains')}
									</Button>
									<Button
										variant={opsTab.value === 'tsig' ? 'default' : 'outline'}
										size="xs"
										onClick={() => (opsTab.value = 'tsig')}
									>
										<KeyRound size={13} />
										{t('TSIG 密钥', 'TSIG Keys')}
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
									<div style={{ display: 'flex', gap: '6px', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between' }}>
										<div style={{ display: 'flex', gap: '6px', flexWrap: 'wrap' }}>
											{quickActions.map((act) => (
												<Button
													key={act.cmd}
													variant="outline"
													size="xs"
													disabled={opsLoading.value}
													onClick={() => void runControl(act.cmd)}
												>
													{act.label()}
												</Button>
											))}
										</div>
										<div style={{ display: 'flex', alignItems: 'center', gap: '6px', fontSize: '12.5px', color: 'var(--cf-muted)' }}>
											<span>{t('日志级别', 'Log Level')}</span>
											<NativeSelect
												size="sm"
												disabled={opsLoading.value}
												modelValue={String(Number(node.verbosity))}
												onChange={(v: string) => void changeVerbosity(Number(v))}
											>
												{[0, 1, 2, 3, 4, 5].map((lvl) => (
													<NativeSelectOption key={lvl} value={String(lvl)}>
														Level {lvl}
													</NativeSelectOption>
												))}
											</NativeSelect>
										</div>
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
															<td class={p.mono}>
																{zs.catalogInvalid ? (
																	<span class={p.pillErr} title={zs.catalogInvalid}>
																		{t('目录异常', 'Invalid')}: {zs.catalogInvalid}
																	</span>
																) : zs.catalogRole ? (
																	<span>
																		{zs.catalogRole}
																		{Number(zs.catalogMembers) > 0 ? ` (${String(zs.catalogMembers)})` : ''}
																	</span>
																) : (
																	'-'
																)}
															</td>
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
											<Input
												class={p.mono}
												placeholder="xfr-key"
												modelValue={tsigForm.name}
												{...{ 'onUpdate:modelValue': (v: string) => (tsigForm.name = v) }}
											/>
										</div>
										<div class={p.field}>
											<label>{t('算法', 'Algorithm')}</label>
											<NativeSelect
												modelValue={tsigForm.algorithm}
												onChange={(v: string) => (tsigForm.algorithm = v)}
											>
												<NativeSelectOption value="hmac-sha256">hmac-sha256</NativeSelectOption>
												<NativeSelectOption value="hmac-sha512">hmac-sha512</NativeSelectOption>
												<NativeSelectOption value="hmac-sha1">hmac-sha1</NativeSelectOption>
											</NativeSelect>
										</div>
										<div class={p.field}>
											<label>{t('Base64 密钥', 'Base64 Secret')}</label>
											<Input
												class={p.mono}
												placeholder="base64=="
												modelValue={tsigForm.secret}
												{...{ 'onUpdate:modelValue': (v: string) => (tsigForm.secret = v) }}
											/>
										</div>
										<div class={p.field}>
											<label>{t('关联域名 (可选)', 'Associate Domain (Optional)')}</label>
											<NativeSelect
												modelValue={tsigForm.zone}
												onChange={(v: string) => (tsigForm.zone = v)}
											>
												<NativeSelectOption value="">{t('选择域名…', 'Select domain…')}</NativeSelectOption>
												{zones.value.map((z) => (
													<NativeSelectOption key={z.id} value={z.name}>
														{z.name}
													</NativeSelectOption>
												))}
											</NativeSelect>
										</div>
										<div style={{ display: 'flex', gap: '6px', flexWrap: 'wrap' }}>
											<Button size="sm" disabled={opsLoading.value} onClick={() => void submitTsig('add')}>
												{t('添加密钥', 'Add Key')}
											</Button>
											<Button variant="outline" size="sm" disabled={opsLoading.value} onClick={() => void submitTsig('update')}>
												{t('更新', 'Update')}
											</Button>
											<Button
												variant="outline"
												size="sm"
												disabled={opsLoading.value || !tsigForm.name.trim() || !tsigForm.zone.trim()}
												onClick={() => void submitTsig('assoc')}
											>
												{t('关联到域名', 'Associate Domain')}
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
										<div style={{ width: '340px', maxWidth: '100%' }}>
											<Input
												class={p.mono}
												placeholder={t('32 位十六进制 Secret（留空自动随机生成）', '32-hex secret (leave blank to auto-generate)')}
												modelValue={cookieSecretInput.value}
												{...{ 'onUpdate:modelValue': (v: string) => (cookieSecretInput.value = v) }}
											/>
										</div>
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
										<h2>{nodeForm.id ? t('编辑服务器', 'Edit Server') : t('连接服务器', 'Add Server')}</h2>
										<p class={p.subtitle}>
											{systemInfo.value?.primaryListenAddr
												? t(
														`填写 NSD 控制地址与认证证书即可连接；主从同步源地址为 ${systemInfo.value.primaryListenAddr}。`,
														`Enter the NSD control address and certificates. Primary sync address: ${systemInfo.value.primaryListenAddr}.`,
													)
												: t(
														'填写 NSD 服务器的控制地址与认证证书，或使用本机 Socket 连接。',
														'Enter the NSD server control address and certificates, or connect via a local socket.',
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
											<label>{t('服务器名称 *', 'Server Name *')}</label>
											<Input
												required
												placeholder="nsd-edge-01"
												modelValue={nodeForm.name}
												{...{ 'onUpdate:modelValue': (v: string) => (nodeForm.name = v) }}
											/>
										</div>
										<div class={p.field}>
											<label>{t('连接方式', 'Connection')}</label>
											<NativeSelect
												modelValue={nodeForm.transport}
												onChange={(v: string) => (nodeForm.transport = v)}
											>
												<NativeSelectOption value="tls">{t('TLS 加密连接 (推荐)', 'TLS (Recommended)')}</NativeSelectOption>
												<NativeSelectOption value="unix">{t('本机 Socket', 'Local Socket')}</NativeSelectOption>
											</NativeSelect>
										</div>
										<div class={p.field}>
											<label>{t('同步方式', 'Sync Mode')}</label>
											<NativeSelect
												modelValue={nodeForm.syncMode}
												onChange={(v: string) => (nodeForm.syncMode = v)}
											>
												<NativeSelectOption value="primary">{t('自动主从同步 (推荐)', 'Automatic Sync (Recommended)')}</NativeSelectOption>
												<NativeSelectOption value="zonefile">{t('本地 Zone 文件重载', 'Local Zonefile Reload')}</NativeSelectOption>
											</NativeSelect>
										</div>
									</div>

									<div class={p.formGrid}>
										<div class={p.field}>
											<label>
												{nodeForm.transport === 'unix'
													? t('Socket 文件路径 *', 'Socket Path *')
													: t('控制地址 (host:port) *', 'Control Address (host:port) *')}
											</label>
											<Input
												required
												class={p.mono}
												placeholder={nodeForm.transport === 'unix' ? '/var/run/nsd-control.sock' : '127.0.0.1:8952'}
												modelValue={nodeForm.controlAddr}
												{...{ 'onUpdate:modelValue': (v: string) => (nodeForm.controlAddr = v) }}
											/>
										</div>
										<div class={p.field}>
											<label>{t('DNS 解析地址 (用于解析测试)', 'DNS Address (for lookup tests)')}</label>
											<Input
												class={p.mono}
												placeholder="127.0.0.1:5353"
												modelValue={nodeForm.dnsAddr}
												{...{ 'onUpdate:modelValue': (v: string) => (nodeForm.dnsAddr = v) }}
											/>
										</div>
										<div class={p.field}>
											<label>{t('默认分组', 'Default Group')}</label>
											<Input
												class={p.mono}
												placeholder="default"
												modelValue={nodeForm.defaultPattern}
												{...{ 'onUpdate:modelValue': (v: string) => (nodeForm.defaultPattern = v) }}
											/>
										</div>
										<div class={p.field}>
											<label>{t('监控指标地址 (可选)', 'Metrics URL (Optional)')}</label>
											<Input
												class={p.mono}
												placeholder="http://127.0.0.1:9153/metrics"
												modelValue={nodeForm.metricsUrl}
												{...{ 'onUpdate:modelValue': (v: string) => (nodeForm.metricsUrl = v) }}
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
												<Textarea
													class={p.codeTextarea}
													style={{ minHeight: '64px' }}
													placeholder="-----BEGIN CERTIFICATE-----"
													modelValue={nodeForm.serverCertPem}
													{...{ 'onUpdate:modelValue': (v: string) => (nodeForm.serverCertPem = v) }}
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
												<Textarea
													class={p.codeTextarea}
													style={{ minHeight: '64px' }}
													placeholder="-----BEGIN CERTIFICATE-----"
													modelValue={nodeForm.clientCertPem}
													{...{ 'onUpdate:modelValue': (v: string) => (nodeForm.clientCertPem = v) }}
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
												<Textarea
													class={p.codeTextarea}
													style={{ minHeight: '64px' }}
													placeholder="-----BEGIN PRIVATE KEY-----"
													modelValue={nodeForm.clientKeyPem}
													{...{ 'onUpdate:modelValue': (v: string) => (nodeForm.clientKeyPem = v) }}
												/>
											</div>
										</>
									)}

									{nodeForm.syncMode === 'primary' && (
										<div class={p.formGrid}>
											<div class={p.field}>
												<label>{t('同步认证 TSIG 密钥名 (可选)', 'Sync TSIG Key Name (Optional)')}</label>
												<Input
													class={p.mono}
													placeholder="sync-key"
													modelValue={nodeForm.tsigKeyName}
													{...{ 'onUpdate:modelValue': (v: string) => (nodeForm.tsigKeyName = v) }}
												/>
											</div>
											<div class={p.field}>
												<label>{t('TSIG 算法', 'TSIG Algorithm')}</label>
												<NativeSelect
													modelValue={nodeForm.tsigAlgorithm}
													onChange={(v: string) => (nodeForm.tsigAlgorithm = v)}
												>
													<NativeSelectOption value="hmac-sha256">hmac-sha256</NativeSelectOption>
													<NativeSelectOption value="hmac-sha512">hmac-sha512</NativeSelectOption>
													<NativeSelectOption value="hmac-sha1">hmac-sha1</NativeSelectOption>
												</NativeSelect>
											</div>
											<div class={p.field}>
												<label>{t('TSIG Base64 密钥 (可选)', 'TSIG Base64 Secret (Optional)')}</label>
												<Input
													class={p.mono}
													placeholder="base64=="
													modelValue={nodeForm.tsigSecret}
													{...{ 'onUpdate:modelValue': (v: string) => (nodeForm.tsigSecret = v) }}
												/>
											</div>
										</div>
									)}

									{nodeForm.syncMode === 'zonefile' && (
										<div class={p.formGrid}>
											<div class={p.field}>
												<label>Zones Directory</label>
												<Input
													class={p.mono}
													placeholder="/var/nsd/zones"
													modelValue={nodeForm.zonesDir}
													{...{ 'onUpdate:modelValue': (v: string) => (nodeForm.zonesDir = v) }}
												/>
											</div>
											<div class={p.field}>
												<label>Zonefile Template</label>
												<Input
													class={p.mono}
													placeholder="%s.zone"
													modelValue={nodeForm.zonefileTemplate}
													{...{ 'onUpdate:modelValue': (v: string) => (nodeForm.zonefileTemplate = v) }}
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
