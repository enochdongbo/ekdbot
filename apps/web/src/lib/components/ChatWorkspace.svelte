<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import { createChatMessage, listChatConversations, listChatMessages } from "../api";
  import type { ChatConversation, ChatMessage, CreateChatMessageInput } from "../types";

  const maxRecordingSeconds = 30;

  let conversations = $state<ChatConversation[]>([]);
  let activeConversationID = $state("");
  let messages = $state<ChatMessage[]>([]);
  let olderCursor = $state("");
  let draft = $state("");
  let loading = $state(true);
  let loadingOlder = $state(false);
  let sending = $state(false);
  let recording = $state(false);
  let sendingVoice = $state(false);
  let errorMessage = $state("");

  let recorder: MediaRecorder | undefined;
  let mediaStream: MediaStream | undefined;
  let recordingChunks: Blob[] = [];
  let pollTimer: ReturnType<typeof setTimeout> | undefined;
  let recordingTimer: ReturnType<typeof setTimeout> | undefined;

  onMount(() => {
    void loadConversations();
  });

  onDestroy(() => {
    clearTimeout(pollTimer);
    clearTimeout(recordingTimer);
    if (recorder?.state === "recording") {
      recorder.onstop = null;
      recorder.onerror = null;
      recorder.stop();
    }
    releaseMicrophone();
  });

  async function loadConversations() {
    loading = true;
    errorMessage = "";
    try {
      const page = await listChatConversations();
      conversations = page.conversations;
      if (!activeConversationID && conversations.length > 0) {
        await openConversation(conversations[0].id);
      } else if (activeConversationID) {
        await loadMessages(activeConversationID);
      }
    } catch (error) {
      errorMessage = error instanceof Error ? error.message : "Could not load conversations.";
    } finally {
      loading = false;
    }
  }

  async function openConversation(id: string) {
    activeConversationID = id;
    messages = [];
    olderCursor = "";
    await loadMessages(id);
  }

  function startNewConversation() {
    clearTimeout(pollTimer);
    activeConversationID = "";
    messages = [];
    olderCursor = "";
    draft = "";
    errorMessage = "";
  }

  async function loadMessages(id: string, cursor = "", append = false) {
    try {
      const page = await listChatMessages(id, cursor);
      if (activeConversationID !== id) return;
      messages = append ? [...page.messages, ...messages] : page.messages;
      olderCursor = page.next_cursor ?? "";
      schedulePoll(id);
    } catch (error) {
      errorMessage = error instanceof Error ? error.message : "Could not load this conversation.";
    }
  }

  function schedulePoll(id: string) {
    clearTimeout(pollTimer);
    if (!messages.some((message) => message.status === "pending" || message.status === "leased")) return;
    pollTimer = setTimeout(() => {
      if (activeConversationID === id) void loadMessages(id);
    }, 1800);
  }

  async function loadOlderMessages() {
    if (!activeConversationID || !olderCursor || loadingOlder) return;
    loadingOlder = true;
    try {
      await loadMessages(activeConversationID, olderCursor, true);
    } finally {
      loadingOlder = false;
    }
  }

  async function sendText(event?: SubmitEvent) {
    event?.preventDefault();
    const content = draft.trim();
    if (!content || sending) return;
    await submitMessage({ content });
    if (!errorMessage) draft = "";
  }

  async function submitMessage(input: CreateChatMessageInput) {
    sending = true;
    errorMessage = "";
    try {
      const result = await createChatMessage(
        { ...input, ...(activeConversationID ? { conversation_id: activeConversationID } : {}) },
        crypto.randomUUID()
      );
      activeConversationID = result.conversation.id;
      conversations = [
        result.conversation,
        ...conversations.filter((conversation) => conversation.id !== result.conversation.id)
      ];
      await loadMessages(result.conversation.id);
      void loadConversations();
    } catch (error) {
      errorMessage = error instanceof Error ? error.message : "Could not send this message.";
    } finally {
      sending = false;
    }
  }

  async function startRecording() {
    errorMessage = "";
    if (!navigator.mediaDevices?.getUserMedia || typeof MediaRecorder === "undefined") {
      errorMessage = "This browser does not support microphone recording.";
      return;
    }
    try {
      mediaStream = await navigator.mediaDevices.getUserMedia({ audio: true });
      recorder = new MediaRecorder(mediaStream);
      recordingChunks = [];
      recorder.ondataavailable = (event) => {
        if (event.data.size > 0) recordingChunks.push(event.data);
      };
      recorder.onerror = () => {
        errorMessage = "Microphone recording failed.";
        recording = false;
        releaseMicrophone();
      };
      recorder.onstop = () => {
        recording = false;
        const clip = new Blob(recordingChunks, { type: recorder?.mimeType || "audio/webm" });
        releaseMicrophone();
        void sendVoice(clip);
      };
      recorder.start();
      recording = true;
      recordingTimer = setTimeout(stopRecording, maxRecordingSeconds * 1000);
    } catch (error) {
      errorMessage = error instanceof Error ? error.message : "Microphone permission was not granted.";
      releaseMicrophone();
    }
  }

  function stopRecording() {
    clearTimeout(recordingTimer);
    if (recorder?.state === "recording") recorder.stop();
    recording = false;
  }

  function releaseMicrophone() {
    mediaStream?.getTracks().forEach((track) => track.stop());
    mediaStream = undefined;
  }

  async function sendVoice(clip: Blob) {
    sendingVoice = true;
    errorMessage = "";
    try {
      const wav = await toMonoWav(clip);
      if (wav.byteLength > 2 * 1024 * 1024) {
        throw new Error("This recording is too large. Try a shorter voice message.");
      }
      await submitMessage({ audio_base64: arrayBufferToBase64(wav) });
    } catch (error) {
      errorMessage = error instanceof Error ? error.message : "Could not process this recording.";
    } finally {
      sendingVoice = false;
    }
  }

  async function toMonoWav(clip: Blob): Promise<ArrayBuffer> {
    const audioContext = new AudioContext();
    try {
      const decoded = await audioContext.decodeAudioData(await clip.arrayBuffer());
      const sampleRate = 16000;
      const offline = new OfflineAudioContext(1, Math.ceil(decoded.duration * sampleRate), sampleRate);
      const source = offline.createBufferSource();
      source.buffer = decoded;
      source.connect(offline.destination);
      source.start();
      const rendered = await offline.startRendering();
      const samples = rendered.getChannelData(0);
      const buffer = new ArrayBuffer(44 + samples.length * 2);
      const view = new DataView(buffer);
      writeASCII(view, 0, "RIFF");
      view.setUint32(4, 36 + samples.length * 2, true);
      writeASCII(view, 8, "WAVE");
      writeASCII(view, 12, "fmt ");
      view.setUint32(16, 16, true);
      view.setUint16(20, 1, true);
      view.setUint16(22, 1, true);
      view.setUint32(24, sampleRate, true);
      view.setUint32(28, sampleRate * 2, true);
      view.setUint16(32, 2, true);
      view.setUint16(34, 16, true);
      writeASCII(view, 36, "data");
      view.setUint32(40, samples.length * 2, true);
      for (let index = 0; index < samples.length; index += 1) {
        const sample = Math.max(-1, Math.min(1, samples[index]));
        view.setInt16(44 + index * 2, sample < 0 ? sample * 0x8000 : sample * 0x7fff, true);
      }
      return buffer;
    } finally {
      await audioContext.close();
    }
  }

  function writeASCII(view: DataView, offset: number, value: string) {
    for (let index = 0; index < value.length; index += 1) {
      view.setUint8(offset + index, value.charCodeAt(index));
    }
  }

  function arrayBufferToBase64(buffer: ArrayBuffer): string {
    const bytes = new Uint8Array(buffer);
    let binary = "";
    for (let offset = 0; offset < bytes.length; offset += 8192) {
      binary += String.fromCharCode(...bytes.subarray(offset, Math.min(offset + 8192, bytes.length)));
    }
    return btoa(binary);
  }

  function messageStatus(message: ChatMessage): string {
    if (message.status === "failed") return "Worker could not finish this message; send it again to retry.";
    if (message.status === "completed" || message.role === "assistant") return "";
    if (message.role === "user" && !message.content) {
      return message.status === "leased" ? "Transcribing on Spark…" : "Waiting for Spark to transcribe…";
    }
    return message.status === "leased" ? "Thinking with Dongbo…" : "Waiting for Dongbo…";
  }

  function formatDate(value: string): string {
    const date = new Date(value);
    return Number.isNaN(date.getTime())
      ? "Date unavailable"
      : new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" }).format(date);
  }
</script>

<div class="grid gap-5 lg:grid-cols-[16rem_minmax(0,1fr)]">
  <aside class="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm shadow-slate-900/[0.03]">
    <button
      class="w-full rounded-lg bg-emerald-800 px-4 py-3 text-sm font-semibold text-white transition hover:bg-emerald-900"
      onclick={startNewConversation}
      type="button"
    >+ New conversation</button>
    <div class="mt-5">
      <h2 class="px-2 text-xs font-semibold uppercase tracking-[0.15em] text-slate-500">Recent conversations</h2>
      {#if loading}
        <p class="px-2 py-5 text-xs text-slate-500">Loading conversations...</p>
      {:else if conversations.length === 0}
        <p class="px-2 py-5 text-xs leading-5 text-slate-500">Your conversations will appear here.</p>
      {:else}
        <ul class="mt-2 space-y-1">
          {#each conversations as conversation (conversation.id)}
            <li>
              <button
                class={`w-full rounded-lg px-3 py-2.5 text-left text-sm transition ${activeConversationID === conversation.id ? "bg-emerald-50 text-emerald-950" : "text-slate-700 hover:bg-slate-50"}`}
                onclick={() => void openConversation(conversation.id)}
                type="button"
              >
                <span class="block truncate font-medium">{conversation.title}</span>
                <span class="mt-1 block text-[11px] text-slate-500">{formatDate(conversation.updated_at)}</span>
              </button>
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  </aside>

  <section class="flex min-h-[70vh] flex-col overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-sm shadow-slate-900/[0.03]">
    <header class="border-b border-slate-100 px-5 py-4 sm:px-7">
      <p class="text-xs font-semibold uppercase tracking-[0.15em] text-emerald-700">EKDBot workspace</p>
      <h2 class="mt-1 text-lg font-semibold text-slate-950">
        {conversations.find((conversation) => conversation.id === activeConversationID)?.title ?? "Start a conversation"}
      </h2>
      <p class="mt-1 text-xs leading-5 text-slate-500">When connected, coding replies use Dongbo Qwen3-Coder and voice is transcribed locally on Spark. Workers cannot edit workspace files or run commands.</p>
    </header>

    {#if errorMessage}
      <div class="mx-5 mt-4 flex items-start justify-between gap-3 rounded-lg border border-rose-200 bg-rose-50 px-3 py-2.5 text-sm text-rose-800 sm:mx-7" role="alert">
        <p>{errorMessage}</p>
        <button class="shrink-0 font-semibold underline" onclick={() => void loadConversations()} type="button">Retry</button>
      </div>
    {/if}

    <div class="flex-1 space-y-5 overflow-y-auto px-5 py-6 sm:px-7">
      {#if olderCursor}
        <button
          class="mx-auto block rounded-lg border border-slate-200 px-3 py-2 text-xs font-medium text-slate-600 hover:bg-slate-50 disabled:opacity-60"
          disabled={loadingOlder}
          onclick={() => void loadOlderMessages()}
          type="button"
        >{loadingOlder ? "Loading..." : "Load older messages"}</button>
      {/if}
      {#if messages.length === 0}
        <div class="mx-auto flex min-h-64 max-w-lg flex-col items-center justify-center text-center">
          <div class="grid size-12 place-items-center rounded-2xl bg-emerald-50 text-xl text-emerald-800" aria-hidden="true">E</div>
          <h3 class="mt-4 text-base font-semibold text-slate-950">What would you like to work on?</h3>
          <p class="mt-2 text-sm leading-6 text-slate-500">Type a question or use the microphone. EKDBot will respond in this conversation.</p>
        </div>
      {:else}
        {#each messages as message (message.id)}
          <article class={`flex ${message.role === "user" ? "justify-end" : "justify-start"}`}>
            <div class={`max-w-[90%] rounded-2xl px-4 py-3 sm:max-w-[80%] ${message.role === "user" ? "bg-emerald-800 text-white" : "border border-slate-200 bg-slate-50 text-slate-900"}`}>
              {#if message.content}
                <p class="whitespace-pre-wrap break-words text-sm leading-6">{message.content}</p>
              {:else}
                <p class="text-sm italic opacity-80">Voice message</p>
              {/if}
              {#if messageStatus(message)}
                <p class={`mt-2 text-xs ${message.status === "failed" ? "text-rose-200" : "opacity-70"}`}>{messageStatus(message)}</p>
              {/if}
              <p class={`mt-2 text-[10px] ${message.role === "user" ? "text-emerald-100" : "text-slate-400"}`}>{formatDate(message.created_at)}</p>
            </div>
          </article>
        {/each}
      {/if}
    </div>

    <form class="border-t border-slate-100 p-4 sm:p-6" onsubmit={sendText}>
      <label class="sr-only" for="chat-message">Message EKDBot</label>
      <textarea
        id="chat-message"
        bind:value={draft}
        class="min-h-24 w-full resize-y rounded-xl border border-slate-200 px-4 py-3 text-sm leading-6 text-slate-950 placeholder:text-slate-400 focus:border-emerald-700 focus:outline-none focus:ring-2 focus:ring-emerald-700/15"
        disabled={sending || recording || sendingVoice}
        maxlength="20000"
        onkeydown={(event) => {
          if (event.key === "Enter" && !event.shiftKey) {
            event.preventDefault();
            void sendText();
          }
        }}
        placeholder="Ask a question or describe what you want to work on..."
        rows="3"
      ></textarea>
      <div class="mt-3 flex flex-wrap items-center justify-between gap-3">
        <p class="text-[11px] leading-5 text-slate-500">Voice clips are limited to 30 seconds; audio is removed after transcription.</p>
        <div class="flex items-center gap-2">
          <button
            class={`rounded-lg border px-3 py-2.5 text-xs font-semibold transition disabled:cursor-not-allowed disabled:opacity-50 ${recording ? "border-rose-300 bg-rose-50 text-rose-800" : "border-slate-200 text-slate-700 hover:bg-slate-50"}`}
            aria-pressed={recording}
            disabled={sending || sendingVoice}
            onclick={() => (recording ? stopRecording() : void startRecording())}
            type="button"
          >{recording ? "Stop and send" : sendingVoice ? "Transcribing..." : "Use microphone"}</button>
          <button
            class="rounded-lg bg-emerald-800 px-4 py-2.5 text-xs font-semibold text-white transition hover:bg-emerald-900 disabled:cursor-not-allowed disabled:opacity-50"
            disabled={sending || recording || sendingVoice || !draft.trim()}
            type="submit"
          >{sending ? "Sending..." : "Send"}</button>
        </div>
      </div>
    </form>
  </section>
</div>
