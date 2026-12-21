import { shallowRef } from 'vue';
import { LuxoClient } from '@/gen/luxo/client';
import type {
	AnalyticsReport,
	AuditLogEntry,
	BindImportPreview,
	BindImportResult,
	CookieSecretState,
	DnsRecord,
	DnssecStatus,
	LookupResult,
	NodeInfo,
	NodeZoneStatus,
	QueryLogEntry,
	QueryLogReport,
	RecordListResult,
	SyncUpdate,
	SystemInfo,
	TsigKey,
	ZoneDetail,
	ZoneRevision,
	ZoneSummary,
} from '@/gen/luxo/types';
import { t } from './i18n';

export { t };

// Explicit $select field masks keep Luxo Binary payloads minimal & strictly typed.
export const SELECT = {
	systemInfo: 'version,syncDriver,primaryListenAddr,catalogZone,nodeCount,zoneCount,recordCount',
	nodeInfo:
		'id,name,transport,controlAddr,dnsAddr,metricsUrl,syncMode,defaultPattern,tsigKeyName,tsigAlgorithm,zonesDir,zonefileTemplate,hasClientCert,healthy,nsdVersion,verbosity,ratelimit,zoneCount,lastError,lastCheckedAt,updatedAt',
	nodeTest: 'ok,nsdVersion,verbosity,ratelimit,serverPid,latencyMs,message',
	controlResult: 'ok,output,error',
	nodeZoneStatus:
		'nodeId,nodeName,zone,pattern,state,role,servedSerial,servedSince,commitSerial,commitSince,notifiedSerial,waitStatus,transferStatus,notifyStatus,catalogRole,catalogSerial,catalogMembers,catalogInvalid,catalogMemberId',
	tsigKey: 'name,secret,algorithm',
	cookieState: 'source,secrets{status,secret}',
	zoneSummary:
		'id,name,pattern,paused,serial,recordCount,proxiedCount,dnssecEnabled,flattenMode,syncStatus,syncedNodes,totalNodes,nameservers,updatedAt',
	zoneDetail:
		'id,name,pattern,paused,serial,primaryNs,adminEmail,soaRefresh,soaRetry,soaExpire,soaMinimum,defaultTtl,flattenMode,proxyIpv4Pool,proxyIpv6Pool,proxyCnameTarget,catalogEnabled,catalogGroup,dnssecEnabled,nameservers,recordCount,proxiedCount,syncStatus,nodeStatuses{nodeId,nodeName,state,servedSerial,commitSerial,synced,lastError},updatedAt',
	syncReport:
		'zoneId,zoneName,serial,syncStatus,nodeStatuses{nodeId,nodeName,state,servedSerial,commitSerial,synced,lastError},message',
	record:
		'id,zoneId,name,fqdn,recordType,content,ttl,proxied,proxiable,priority,dataJson,comment,tags,disabled,flattenedIps,effectiveTarget,updatedAt',
	recordList:
		'total,page,pageSize,items{id,zoneId,name,fqdn,recordType,content,ttl,proxied,proxiable,priority,dataJson,comment,tags,disabled,flattenedIps,effectiveTarget,updatedAt}',
	batchResult: 'affected,serial,syncStatus',
	bindPreview: 'totalParsed,toAdd,toSkip,warnings,items{name,recordType,content,ttl,status,reason}',
	bindResult: 'imported,skipped,serial,syncStatus',
	lookupResult:
		'nodeId,nodeName,serverAddr,rcode,authoritative,rttMs,matched,error,answers{name,recordType,ttl,value}',
	dnssecStatus:
		'zoneId,enabled,status,algorithm,algorithmCode,keyTag,digestType,digestAlgorithm,digest,dsRecord,publicKey,kskCreatedAt,zskCreatedAt,signatureValidUntil',
	revision: 'id,zoneId,oldSerial,newSerial,summary,actor,addedLines,deletedLines,createdAt',
	auditLog: 'id,action,resourceType,resourceId,actor,summary,detailJson,createdAt',
	analytics:
		'zoneName,rangeLabel,totalQueries,avgQps,nxdomainRate,servfailRate,udpQueries,tcpQueries,tlsQueries,ipv4Queries,ipv6Queries,series{timestamp,queries,qps,nxdomain,servfail,udp,tcp,tls},qtypes{label,count},rcodes{label,count}',
	queryLogReport:
		'enabled,listenAddr,totalBuffered,entries{timestamp,identity,messageType,protocol,clientIp,qname,qtype,rcode,responseBytes},topDomains{label,count},topClients{label,count}',
	syncUpdate: 'zoneId,zoneName,serial,syncStatus,syncedNodes,totalNodes,message,timestamp',
} as const;

// Primary Luxo HTTP Binary Client (defaults to Binary mode over POST /luvia).
export const client = LuxoClient.create(`${location.origin}/luvia`, { mode: 'binary' });

export const systemInfo = shallowRef<SystemInfo>();
export const zones = shallowRef<ZoneSummary[]>([]);
export const activeZone = shallowRef<ZoneDetail>();
export const nodes = shallowRef<NodeInfo[]>([]);
export const loading = shallowRef(false);
export const notice = shallowRef<{ message: string; error: boolean }>();
export const lastSyncUpdate = shallowRef<SyncUpdate>();
export const wsConnected = shallowRef(false);

let noticeTimer: ReturnType<typeof setTimeout>;
export function notify(message: string, error = false): void {
	clearTimeout(noticeTimer);
	notice.value = { message, error };
	noticeTimer = setTimeout(() => {
		notice.value = undefined;
	}, error ? 7000 : 3500);
}

export function errorMessage(err: unknown): string {
	if (err && typeof err === 'object' && 'message' in err) {
		return String((err as { message: unknown }).message);
	}
	return String(err);
}

export async function refreshOverview(): Promise<void> {
	loading.value = true;
	try {
		const [info, zList, nList] = await Promise.all([
			client.getSystemInfo({ $select: SELECT.systemInfo }),
			client.listZones({ search: null, $select: SELECT.zoneSummary }),
			client.listNodes({ $select: SELECT.nodeInfo }),
		]);
		systemInfo.value = info as unknown as SystemInfo;
		zones.value = zList as unknown as ZoneSummary[];
		nodes.value = nList as unknown as NodeInfo[];
	} finally {
		loading.value = false;
	}
}

export async function loadZoneDetail(id: string): Promise<ZoneDetail> {
	const detail = (await client.getZone({ id, $select: SELECT.zoneDetail })) as unknown as ZoneDetail;
	activeZone.value = detail;
	return detail;
}

// Start Luxo WebSocket real-time sync stream subscription (/luvia WS Binary).
let wsClient: LuxoClient | undefined;
let wsUnsub: (() => void) | undefined;

export function startSyncStream(): void {
	if (wsClient) return;
	try {
		const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
		wsClient = LuxoClient.create(`${proto}//${location.host}/luvia`, { mode: 'binary' });
		void wsClient
			.subscribeWatchSyncStatus(
				{ zoneId: null, $select: SELECT.syncUpdate },
				(ev) => {
					wsConnected.value = true;
					const update = ev as unknown as SyncUpdate;
					lastSyncUpdate.value = update;
					if (activeZone.value && activeZone.value.id === update.zoneId) {
						void loadZoneDetail(update.zoneId);
					}
					void refreshOverview();
				},
				{
					onError: () => {
						wsConnected.value = false;
					},
				},
			)
			.then((unsub) => {
				wsUnsub = unsub;
				wsConnected.value = true;
			})
			.catch(() => {
				wsConnected.value = false;
			});
	} catch {
		wsConnected.value = false;
	}
}

export function stopSyncStream(): void {
	wsUnsub?.();
	wsUnsub = undefined;
	wsClient?.close();
	wsClient = undefined;
	wsConnected.value = false;
}

export type {
	AnalyticsReport,
	AuditLogEntry,
	BindImportPreview,
	BindImportResult,
	CookieSecretState,
	DnsRecord,
	DnssecStatus,
	LookupResult,
	NodeInfo,
	NodeZoneStatus,
	QueryLogEntry,
	QueryLogReport,
	RecordListResult,
	SyncUpdate,
	SystemInfo,
	TsigKey,
	ZoneDetail,
	ZoneRevision,
	ZoneSummary,
};
