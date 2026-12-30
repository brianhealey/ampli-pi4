<script lang="ts">
	import { amplipi } from '$lib/store.svelte';
	import { api, apiErrorMessage } from '$lib/api';
	import type { Stream } from '$lib/types';

	let showCreateDialog = $state(false);
	let newStreamName = $state('');
	let newStreamType = $state('spotify');
	let newStreamConfig = $state<Record<string, string>>({});
	// Kept separate from newStreamConfig because that map is all strings, and
	// the backend's ConfigInt only accepts a JSON number — a string "320" would
	// silently fall back to the default.
	let newStreamBitrate = $state(160);

	let editingStream = $state<Stream | null>(null);
	let editStreamName = $state('');
	// go-librespot accepts 96, 160 or 320 kbps. 320 needs Spotify Premium, so
	// 160 stays the default rather than silently breaking free accounts.
	let editStreamBitrate = $state(160);
	let editStreamConfig = $state<Record<string, string>>({});

	const streamTypes = [
		{ value: 'spotify', label: 'Spotify Connect', icon: '🎵' },
		{ value: 'airplay', label: 'AirPlay', icon: '📡' },
		{ value: 'pandora', label: 'Pandora', icon: '🎙️' },
		{ value: 'internetradio', label: 'Internet Radio', icon: '📻' },
		{ value: 'lms', label: 'Logitech Media Server', icon: '🔊' },
		{ value: 'dlna', label: 'DLNA/UPnP', icon: '🌐' }
	];

	async function createStream() {
		if (!newStreamName.trim()) return;

		try {
			const config: Record<string, unknown> = { ...newStreamConfig };

			// Add type-specific defaults
			if (newStreamType === 'internetradio' && !config.url) {
				alert('URL is required for Internet Radio');
				return;
			}

			if (newStreamType === 'spotify' || newStreamType === 'spotify_connect') {
				config.bitrate = newStreamBitrate;
			}

			await api.createStream({
				name: newStreamName,
				type: newStreamType,
				config
			});

			showCreateDialog = false;
			newStreamName = '';
			newStreamType = 'spotify';
			newStreamConfig = {};
			newStreamBitrate = 160;
		} catch (err) {
			console.error('Failed to create stream:', err);
			alert('Failed to create stream: ' + apiErrorMessage(err));
		}
	}

	async function execCommand(streamId: number, command: string) {
		try {
			await api.execStreamCommand(streamId, command);
		} catch (err) {
			console.error('Failed to execute command:', err);
		}
	}

	async function deleteStream(streamId: number) {
		if (!confirm('Delete this stream?')) return;

		try {
			await api.deleteStream(streamId);
		} catch (err) {
			console.error('Failed to delete stream:', err);
		}
	}

	function startEditStream(stream: Stream) {
		editingStream = stream;
		editStreamName = stream.name;
		editStreamBitrate = (stream.config?.bitrate as number) ?? 160;
		// The password is never shown; an empty box keeps the saved one.
		editStreamConfig = {
			url: (stream.config?.url as string) ?? '',
			user: (stream.config?.user as string) ?? '',
			password: ''
		};
	}

	async function saveStreamEdit() {
		if (!editingStream || !editStreamName.trim()) return;

		try {
			const update: { name: string; config?: Record<string, unknown> } = { name: editStreamName };
			if (isSpotify(editingStream)) {
				update.config = { ...editingStream.config, bitrate: editStreamBitrate };
			} else if (isRadio(editingStream.type)) {
				update.config = { url: editStreamConfig.url.trim() };
			} else if (editingStream.type === 'pandora') {
				update.config = { user: editStreamConfig.user.trim() };
				if (editStreamConfig.password) update.config.password = editStreamConfig.password;
			}
			await api.updateStream(editingStream.id, update);
			editingStream = null;
			editStreamName = '';
			editStreamConfig = {};
		} catch (err) {
			console.error('Failed to update stream:', err);
			alert('Failed to update stream: ' + apiErrorMessage(err));
		}
	}

	// go-librespot is used for both stream type spellings.
	function isSpotify(stream: Stream): boolean {
		return stream.type === 'spotify' || stream.type === 'spotify_connect';
	}

	// RCA and Aux pass straight through the amp: there is nothing to control.
	function isAnalog(type: string): boolean {
		return type === 'rca' || type === 'aux';
	}

	function isRadio(type: string): boolean {
		return type === 'internetradio' || type === 'internet_radio';
	}

	function getStreamIcon(type: string): string {
		const icons: Record<string, string> = {
			spotify: '🎵',
			spotify_connect: '🎵',
			airplay: '📡',
			pandora: '🎙️',
			internetradio: '📻',
			internet_radio: '📻',
			lms: '🔊',
			dlna: '🌐',
			bluetooth: '📱',
			rca: '🔌',
			aux: '🎧',
			fm_radio: '📻',
			file_player: '📁'
		};
		return icons[type] || '🎵';
	}

	function getStatusColor(state: string): string {
		switch (state) {
			case 'playing':
				return 'text-green-600 dark:text-green-400';
			case 'paused':
				return 'text-yellow-600 dark:text-yellow-400';
			case 'stopped':
				return 'text-gray-600 dark:text-gray-400';
			case 'error':
				return 'font-medium text-red-600 dark:text-red-400';
			default:
				return 'text-gray-500 dark:text-gray-500';
		}
	}
</script>

<!-- Settings that depend on the stream type, shared by both dialogs -->
{#snippet configFields(type: string, config: Record<string, string>, idPrefix: string, editing: boolean)}
	{#if isRadio(type)}
		<div class="mb-4">
			<label for="{idPrefix}-url" class="mb-1 block text-sm font-medium text-gray-700 dark:text-gray-300">
				Stream URL
			</label>
			<input
				id="{idPrefix}-url"
				type="url"
				bind:value={config.url}
				placeholder="http://example.com/stream.mp3"
				class="w-full rounded-lg border border-gray-300 px-3 py-2 focus:border-blue-500 focus:ring-2 focus:ring-blue-500 dark:border-gray-600 dark:bg-gray-700 dark:text-white"
			/>
		</div>
	{:else if type === 'pandora'}
		<div class="mb-4">
			<label for="{idPrefix}-username" class="mb-1 block text-sm font-medium text-gray-700 dark:text-gray-300">
				Pandora email
			</label>
			<input
				id="{idPrefix}-username"
				type="email"
				autocomplete="off"
				bind:value={config.user}
				class="w-full rounded-lg border border-gray-300 px-3 py-2 focus:border-blue-500 focus:ring-2 focus:ring-blue-500 dark:border-gray-600 dark:bg-gray-700 dark:text-white"
			/>
		</div>
		<div class="mb-4">
			<label for="{idPrefix}-password" class="mb-1 block text-sm font-medium text-gray-700 dark:text-gray-300">
				Pandora password
			</label>
			<input
				id="{idPrefix}-password"
				type="password"
				autocomplete="new-password"
				bind:value={config.password}
				class="w-full rounded-lg border border-gray-300 px-3 py-2 focus:border-blue-500 focus:ring-2 focus:ring-blue-500 dark:border-gray-600 dark:bg-gray-700 dark:text-white"
			/>
			{#if editing}
				<p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
					Leave empty to keep the saved password.
				</p>
			{/if}
		</div>
	{/if}
{/snippet}

<div class="p-4 md:p-6">
	<div class="mb-6 flex items-center justify-between">
		<div>
			<h2 class="text-2xl font-bold text-gray-900 dark:text-white">Streams</h2>
			<p class="text-sm text-gray-600 dark:text-gray-400">Manage audio streaming services</p>
		</div>

		<button
			onclick={() => (showCreateDialog = true)}
			class="rounded-lg bg-blue-600 px-4 py-2 text-sm font-medium text-white hover:bg-blue-700 dark:bg-blue-500 dark:hover:bg-blue-600"
		>
			+ Create Stream
		</button>
	</div>

	<div class="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
		{#each amplipi.streams as stream (stream.id)}
			<div
				class="rounded-lg border border-gray-200 bg-white p-4 shadow-sm dark:border-gray-700 dark:bg-gray-800"
			>
				<!-- Stream header -->
				<div class="mb-3 flex items-start justify-between">
					<div class="flex items-center gap-2">
						<span class="text-2xl">{getStreamIcon(stream.type)}</span>
						<div>
							<h3 class="font-semibold text-gray-900 dark:text-white">
								{stream.name}
								{#if stream.type === 'rca' && stream.config?.index !== undefined}
									<span class="text-xs text-gray-500 dark:text-gray-400">
										(Source {(stream.config.index as number) + 1})
									</span>
								{/if}
							</h3>
							<p class="text-xs text-gray-600 dark:text-gray-400">{stream.type}</p>
						</div>
					</div>

					<div class="flex gap-1">
						{#if stream.type === 'rca' || stream.type === 'aux'}
							<button
								onclick={() => startEditStream(stream)}
								class="rounded p-1 text-blue-600 hover:bg-blue-50 dark:text-blue-400 dark:hover:bg-blue-900/20"
								title="Rename"
							>
								✏️
							</button>
						{:else}
							<button
								onclick={() => startEditStream(stream)}
								class="rounded p-1 text-blue-600 hover:bg-blue-50 dark:text-blue-400 dark:hover:bg-blue-900/20"
								title="Edit"
							>
								✏️
							</button>
							<button
								onclick={() => deleteStream(stream.id)}
								class="rounded p-1 text-red-600 hover:bg-red-50 dark:text-red-400 dark:hover:bg-red-900/20"
								title="Delete"
							>
								🗑️
							</button>
						{/if}
					</div>
				</div>

				<!-- Stream info -->
				{#if stream.info}
					<div class="mb-3 rounded-lg bg-gray-50 p-3 dark:bg-gray-700/50">
						{#if stream.info.state}
							<div class="mb-1 flex items-center justify-between">
								<span class="text-xs font-medium text-gray-700 dark:text-gray-300">Status</span>
								<span class="text-xs {getStatusColor(stream.info.state)}">
									{stream.info.state === 'error'
										? 'not working'
										: isAnalog(stream.type)
											? 'always on'
											: stream.info.state}
								</span>
							</div>
						{/if}

						{#if stream.info.error}
							<p class="break-words text-xs text-red-600 dark:text-red-400">{stream.info.error}</p>
							{#if stream.type === 'pandora' && !stream.config?.user}
								<button
									onclick={() => startEditStream(stream)}
									class="mt-2 text-xs font-medium text-blue-600 hover:underline dark:text-blue-400"
								>
									Add Pandora login
								</button>
							{/if}
						{/if}

						{#if stream.info.track}
							<p class="mb-1 text-sm font-medium text-gray-900 dark:text-white">
								{stream.info.track}
							</p>
						{/if}

						{#if stream.info.artist}
							<p class="text-xs text-gray-600 dark:text-gray-400">
								{stream.info.artist}
								{#if stream.info.album} • {stream.info.album}{/if}
							</p>
						{/if}

						{#if stream.info.station}
							<p class="text-xs text-gray-600 dark:text-gray-400">{stream.info.station}</p>
						{/if}
					</div>
				{/if}

				<!-- Playback controls -->
				{#if !isAnalog(stream.type) && ['playing', 'paused'].includes(stream.info?.state ?? '')}
					<div class="flex items-center justify-center gap-2">
						<button
							onclick={() => execCommand(stream.id, 'prev')}
							class="rounded-lg p-2 hover:bg-gray-100 dark:hover:bg-gray-700"
							title="Previous"
						>
							⏮️
						</button>

						{#if stream.info?.state === 'playing'}
							<button
								onclick={() => execCommand(stream.id, 'pause')}
								class="rounded-lg bg-gray-100 p-3 hover:bg-gray-200 dark:bg-gray-700 dark:hover:bg-gray-600"
								title="Pause"
							>
								⏸️
							</button>
						{:else}
							<button
								onclick={() => execCommand(stream.id, 'play')}
								class="rounded-lg bg-blue-100 p-3 hover:bg-blue-200 dark:bg-blue-900/20 dark:hover:bg-blue-900/30"
								title="Play"
							>
								▶️
							</button>
						{/if}

						<button
							onclick={() => execCommand(stream.id, 'next')}
							class="rounded-lg p-2 hover:bg-gray-100 dark:hover:bg-gray-700"
							title="Next"
						>
							⏭️
						</button>

						<button
							onclick={() => execCommand(stream.id, 'stop')}
							class="rounded-lg p-2 hover:bg-gray-100 dark:hover:bg-gray-700"
							title="Stop"
						>
							⏹️
						</button>
					</div>
				{/if}

				<!-- Disabled indicator -->
				{#if stream.disabled}
					<div class="mt-2 rounded bg-yellow-50 px-2 py-1 text-center text-xs text-yellow-700 dark:bg-yellow-900/20 dark:text-yellow-400">
						Disabled
					</div>
				{/if}
			</div>
		{/each}
	</div>

	{#if amplipi.streams.length === 0}
		<div
			class="rounded-lg border-2 border-dashed border-gray-300 p-12 text-center dark:border-gray-700"
		>
			<p class="text-gray-500 dark:text-gray-400">No streams available</p>
		</div>
	{/if}
</div>

<!-- Create stream dialog -->
{#if showCreateDialog}
	<div
		class="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4"
		role="dialog"
		aria-modal="true"
		onclick={(e) => {
			if (e.target === e.currentTarget) showCreateDialog = false;
		}}
		onkeydown={(e) => {
			if (e.key === 'Escape') showCreateDialog = false;
		}}
	>
		<div
			class="w-full max-w-md rounded-lg bg-white p-6 shadow-xl dark:bg-gray-800"
			role="document"
			onclick={(e) => e.stopPropagation()}
		>
			<h3 class="mb-4 text-lg font-semibold text-gray-900 dark:text-white">Create Stream</h3>

			<div class="mb-4">
				<label for="stream-name" class="mb-1 block text-sm font-medium text-gray-700 dark:text-gray-300">
					Stream Name
				</label>
				<input
					id="stream-name"
					type="text"
					bind:value={newStreamName}
					placeholder="e.g., My Spotify"
					class="w-full rounded-lg border border-gray-300 px-3 py-2 focus:border-blue-500 focus:ring-2 focus:ring-blue-500 dark:border-gray-600 dark:bg-gray-700 dark:text-white"
				/>
			</div>

			<div class="mb-4">
				<label for="stream-type" class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300">
					Stream Type
				</label>
				<select
					id="stream-type"
					bind:value={newStreamType}
					class="w-full rounded-lg border border-gray-300 px-3 py-2 focus:border-blue-500 focus:ring-2 focus:ring-blue-500 dark:border-gray-600 dark:bg-gray-700 dark:text-white"
				>
					{#each streamTypes as type}
						<option value={type.value}>{type.icon} {type.label}</option>
					{/each}
				</select>
			</div>

			<!-- Type-specific fields -->
			{#if newStreamType === 'spotify' || newStreamType === 'spotify_connect'}
				<div class="mb-4">
					<label
						for="stream-bitrate"
						class="mb-1 block text-sm font-medium text-gray-700 dark:text-gray-300"
					>
						Audio quality
					</label>
					<select
						id="stream-bitrate"
						bind:value={newStreamBitrate}
						class="w-full rounded-lg border border-gray-300 px-3 py-2 focus:border-blue-500 focus:ring-2 focus:ring-blue-500 dark:border-gray-600 dark:bg-gray-700 dark:text-white"
					>
						<option value={96}>Low — 96 kbps</option>
						<option value={160}>Normal — 160 kbps</option>
						<option value={320}>High — 320 kbps (requires Premium)</option>
					</select>
					<p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
						320 kbps needs a Spotify Premium account; free accounts cap at 160.
					</p>
				</div>
			{/if}

			{@render configFields(newStreamType, newStreamConfig, 'stream', false)}

			<div class="flex gap-2">
				<button
					onclick={() => {
						showCreateDialog = false;
						newStreamName = '';
						newStreamType = 'spotify';
						newStreamConfig = {};
					}}
					class="flex-1 rounded-lg border border-gray-300 px-4 py-2 text-sm font-medium text-gray-700 hover:bg-gray-50 dark:border-gray-600 dark:text-gray-300 dark:hover:bg-gray-700"
				>
					Cancel
				</button>
				<button
					onclick={createStream}
					disabled={!newStreamName.trim()}
					class="flex-1 rounded-lg bg-blue-600 px-4 py-2 text-sm font-medium text-white hover:bg-blue-700 disabled:opacity-50 dark:bg-blue-500 dark:hover:bg-blue-600"
				>
					Create
				</button>
			</div>
		</div>
	</div>
{/if}

<!-- Edit stream dialog -->
{#if editingStream}
	<div
		class="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4"
		role="dialog"
		aria-modal="true"
		onclick={(e) => {
			if (e.target === e.currentTarget) {
				editingStream = null;
				editStreamName = '';
			}
		}}
		onkeydown={(e) => {
			if (e.key === 'Escape') {
				editingStream = null;
				editStreamName = '';
			}
		}}
	>
		<div
			class="w-full max-w-md rounded-lg bg-white p-6 shadow-xl dark:bg-gray-800"
			role="document"
			onclick={(e) => e.stopPropagation()}
		>
			<h3 class="mb-4 text-lg font-semibold text-gray-900 dark:text-white">
				{editingStream.type === 'rca' || editingStream.type === 'aux' ? 'Rename' : 'Edit'} Stream
			</h3>

			<div class="mb-4">
				<label for="edit-stream-name" class="mb-1 block text-sm font-medium text-gray-700 dark:text-gray-300">
					Stream Name
				</label>
				<input
					id="edit-stream-name"
					type="text"
					bind:value={editStreamName}
					placeholder="e.g., Front Porch RCA"
					class="w-full rounded-lg border border-gray-300 px-3 py-2 focus:border-blue-500 focus:ring-2 focus:ring-blue-500 dark:border-gray-600 dark:bg-gray-700 dark:text-white"
					autofocus
				/>
			</div>

			{#if isSpotify(editingStream)}
				<div class="mb-4">
					<label
						for="edit-stream-bitrate"
						class="mb-1 block text-sm font-medium text-gray-700 dark:text-gray-300"
					>
						Audio quality
					</label>
					<select
						id="edit-stream-bitrate"
						bind:value={editStreamBitrate}
						class="w-full rounded-lg border border-gray-300 px-3 py-2 focus:border-blue-500 focus:ring-2 focus:ring-blue-500 dark:border-gray-600 dark:bg-gray-700 dark:text-white"
					>
						<option value={96}>Low — 96 kbps</option>
						<option value={160}>Normal — 160 kbps</option>
						<option value={320}>High — 320 kbps (requires Premium)</option>
					</select>
					<p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
						320 kbps needs a Spotify Premium account; free accounts cap at 160.
					</p>
				</div>
			{/if}

			{@render configFields(editingStream.type, editStreamConfig, 'edit-stream', true)}

			{#if editingStream.type === 'rca'}
				<p class="mb-4 text-sm text-gray-600 dark:text-gray-400">
					This RCA input is connected to Source {editingStream.config?.index !== undefined ? (editingStream.config.index as number) + 1 : 'Unknown'}.
					Give it a descriptive name like "CD Player" or "Turntable".
				</p>
			{/if}

			<div class="flex gap-2">
				<button
					onclick={() => {
						editingStream = null;
						editStreamName = '';
					}}
					class="flex-1 rounded-lg border border-gray-300 px-4 py-2 text-sm font-medium text-gray-700 hover:bg-gray-50 dark:border-gray-600 dark:text-gray-300 dark:hover:bg-gray-700"
				>
					Cancel
				</button>
				<button
					onclick={saveStreamEdit}
					disabled={!editStreamName.trim()}
					class="flex-1 rounded-lg bg-blue-600 px-4 py-2 text-sm font-medium text-white hover:bg-blue-700 disabled:opacity-50 dark:bg-blue-500 dark:hover:bg-blue-600"
				>
					Save
				</button>
			</div>
		</div>
	</div>
{/if}
