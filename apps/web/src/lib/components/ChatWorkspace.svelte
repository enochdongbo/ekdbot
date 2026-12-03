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

<div class="grid min-h-0 flex-1 grid-rows-[auto_minmax(0,1fr)] gap-3 lg:grid-cols-[17rem_minmax(0,1fr)] lg:grid-rows-1">
  <aside class="flex max-h-24 min-h-0 gap-2 overflow-x-auto rounded-2xl border border-slate-200 bg-white p-2 lg:max-h-none lg:flex-col lg:overflow-x-hidden lg:overflow-y-auto lg:p-3">
    <button
      class="min-w-36 shrink-0 rounded-xl bg-emerald-800 px-4 py-3 text-left text-sm font-semibold text-white transition hover:bg-emerald-900 lg:w-full"
      onclick={startNewConversation}
      type="button"
    >＋ New chat</button>
    <div class="min-w-0 flex-1 lg:mt-5">
      <h2 class="hidden px-2 text-xs font-semibold uppercase tracking-[0.15em] text-slate-500 lg:block">Recent conversations</h2>
      {#if loading}
        <p class="hidden px-2 py-5 text-xs text-slate-500 lg:block">Loading conversations...</p>
      {:else if conversations.length === 0}
        <p class="hidden px-2 py-5 text-xs leading-5 text-slate-500 lg:block">Your conversations will appear here.</p>
      {:else}
        <ul class="flex min-w-0 gap-2 lg:mt-2 lg:flex-col lg:gap-1">
          {#each conversations as conversation (conversation.id)}
            <li class="min-w-36 shrink-0 lg:min-w-0">
              <button
                class={`w-full rounded-xl px-3 py-2.5 text-left text-sm transition ${activeConversationID === conversation.id ? "bg-emerald-50 text-emerald-950" : "text-slate-700 hover:bg-slate-50"}`}
                onclick={() => void openConversation(conversation.id)}
                type="button"
              >
                <span class="block truncate font-medium">{conversation.title}</span>
                <span class="mt-1 hidden text-[11px] text-slate-500 lg:block">{formatDate(conversation.updated_at)}</span>
              </button>
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  </aside>

  <section aria-label="Chat conversation" class="flex min-h-0 flex-col overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-sm shadow-slate-900/[0.04]">
    <header class="flex shrink-0 flex-wrap items-center justify-between gap-3 border-b border-slate-200 bg-white px-4 py-3 sm:px-6">
      <div class="min-w-0">
        <p class="text-[11px] font-semibold uppercase tracking-[0.15em] text-emerald-700">EKDBot · local assistants</p>
        <h2 class="mt-0.5 truncate text-base font-semibold text-slate-950">
          {conversations.find((conversation) => conversation.id === activeConversationID)?.title ?? "New conversation"}
        </h2>
      </div>
      <div class="flex shrink-0 items-center gap-2">
        <span class="rounded-full bg-indigo-50 px-3 py-1.5 text-[11px] font-medium text-indigo-800">Coding · Dongbo</span>
        <span class="rounded-full bg-emerald-50 px-3 py-1.5 text-[11px] font-medium text-emerald-800">Voice · Spark</span>
      </div>
    </header>

    {#if errorMessage}
      <div class="mx-4 mt-3 flex shrink-0 items-start justify-between gap-3 rounded-xl border border-rose-200 bg-rose-50 px-3 py-2.5 text-sm text-rose-800 sm:mx-6" role="alert">
        <p>{errorMessage}</p>
        <button class="shrink-0 font-semibold underline" onclick={() => void loadConversations()} type="button">Retry</button>
      </div>
    {/if}

    <div class="min-h-0 flex-1 space-y-5 overflow-y-auto bg-slate-50/70 px-4 py-5 sm:px-8 sm:py-7">
      {#if olderCursor}
        <button
          class="mx-auto block rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-600 hover:bg-slate-50 disabled:opacity-60"
          disabled={loadingOlder}
          onclick={() => void loadOlderMessages()}
          type="button"
        >{loadingOlder ? "Loading..." : "Load older messages"}</button>
      {/if}
      {#if messages.length === 0}
        <div class="mx-auto flex min-h-full max-w-2xl flex-col items-center justify-center px-4 py-10 text-center">
          <div class="grid size-14 place-items-center rounded-2xl bg-emerald-800 text-lg font-semibold text-white shadow-sm" aria-hidden="true">E</div>
          <p class="mt-5 text-xs font-semibold uppercase tracking-[0.16em] text-emerald-700">Your workspace</p>
          <h3 class="mt-2 text-2xl font-semibold tracking-tight text-slate-950">What can I help you with?</h3>
          <p class="mt-3 max-w-lg text-sm leading-6 text-slate-600">Ask a question, share code for review, or start a voice conversation. Responses appear here as your local workers process them.</p>
        </div>
      {:else}
        {#each messages as message (message.id)}
          <article class={`mx-auto flex w-full max-w-6xl ${message.role === "user" ? "justify-end" : "justify-start"}`}>
            <div class={`w-fit max-w-[92%] rounded-2xl px-4 py-3 shadow-sm sm:max-w-[82%] ${message.role === "user" ? "bg-emerald-800 text-white" : "border border-slate-200 bg-white text-slate-900"}`}>
              <p class={`mb-1.5 text-[10px] font-semibold uppercase tracking-[0.12em] ${message.role === "user" ? "text-emerald-100" : "text-slate-500"}`}>
                {message.role === "user" ? "You" : "EKDBot"}
              </p>
              {#if message.content}
                <p class="whitespace-pre-wrap break-words text-[15px] leading-7">{message.content}</p>
              {:else}
                <p class="text-sm italic opacity-80">Voice message</p>
              {/if}
              {#if messageStatus(message)}
                <p class={`mt-2 text-xs ${message.status === "failed" && message.role === "user" ? "text-rose-200" : "opacity-70"}`}>{messageStatus(message)}</p>
              {/if}
              <p class={`mt-2 text-[10px] ${message.role === "user" ? "text-emerald-100" : "text-slate-400"}`}>{formatDate(message.created_at)}</p>
            </div>
          </article>
        {/each}
      {/if}
    </div>

    <form class="shrink-0 border-t border-slate-200 bg-white p-3 sm:p-4" onsubmit={sendText}>
      <div class="mx-auto max-w-6xl rounded-2xl border border-slate-300 bg-white p-2 shadow-sm transition focus-within:border-emerald-600 focus-within:ring-2 focus-within:ring-emerald-700/10">
        <label class="sr-only" for="chat-message">Message EKDBot</label>
        <textarea
          id="chat-message"
          bind:value={draft}
          class="max-h-40 min-h-16 w-full resize-y bg-transparent px-3 py-2 text-[15px] leading-6 text-slate-950 placeholder:text-slate-400 focus:outline-none disabled:opacity-60"
          disabled={sending || recording || sendingVoice}
          maxlength="20000"
          onkeydown={(event) => {
            if (event.key === "Enter" && !event.shiftKey) {
              event.preventDefault();
              void sendText();
            }
          }}
          placeholder="Message EKDBot..."
          rows="2"
        ></textarea>
        <div class="flex flex-wrap items-center justify-between gap-2 px-2 pb-1">
          <p class="text-[11px] text-slate-500">Local models · Enter to send · Shift + Enter for a new line</p>
          <div class="flex items-center gap-2">
            <button
              class={`rounded-xl border px-3 py-2 text-xs font-semibold transition disabled:cursor-not-allowed disabled:opacity-50 ${recording ? "border-rose-300 bg-rose-50 text-rose-800" : "border-slate-200 text-slate-700 hover:bg-slate-50"}`}
              aria-pressed={recording}
              disabled={sending || sendingVoice}
              onclick={() => (recording ? stopRecording() : void startRecording())}
              type="button"
            >{recording ? "Stop recording" : sendingVoice ? "Transcribing..." : "Use microphone"}</button>
            <button
              class="rounded-xl bg-emerald-800 px-4 py-2 text-xs font-semibold text-white transition hover:bg-emerald-900 disabled:cursor-not-allowed disabled:opacity-50"
              disabled={sending || recording || sendingVoice || !draft.trim()}
              type="submit"
            >{sending ? "Sending..." : "Send"}</button>
          </div>
        </div>
      </div>
    </form>
  </section>
</div>
