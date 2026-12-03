<script lang="ts">
  import { createTask, listTasks, signOut } from "../api";
  import type { CreateTaskInput, Task } from "../types";
  import ChatWorkspace from "./ChatWorkspace.svelte";
  import TaskForm from "./TaskForm.svelte";
  import TaskList from "./TaskList.svelte";

  let { email, onSignedOut }: {
    email: string;
    onSignedOut: () => void;
  } = $props();

  let tasks = $state<Task[]>([]);
  let activeTab = $state<"chat" | "tasks">("chat");
  let tasksLoaded = $state(false);
  let nextCursor = $state("");
  let loading = $state(true);
  let loadingMore = $state(false);
  let submittingTask = $state(false);
  let signingOut = $state(false);
  let errorMessage = $state("");

  async function loadTasks(cursor = "", append = false) {
    if (append) loadingMore = true;
    else loading = true;
    errorMessage = "";
    try {
      const page = await listTasks(cursor);
      tasks = append ? [...tasks, ...page.tasks] : page.tasks;
      nextCursor = page.next_cursor ?? "";
      tasksLoaded = true;
    } catch (error) {
      errorMessage = error instanceof Error ? error.message : "Could not load tasks.";
    } finally {
      loading = false;
      loadingMore = false;
    }
  }

  async function submitTask(input: CreateTaskInput, idempotencyKey: string): Promise<boolean> {
    submittingTask = true;
    errorMessage = "";
    try {
      await createTask(input, idempotencyKey);
      await loadTasks();
      return true;
    } catch (error) {
      errorMessage = error instanceof Error ? error.message : "Could not create the task.";
      return false;
    } finally {
      submittingTask = false;
    }
  }

  async function logout() {
    signingOut = true;
    errorMessage = "";
    try {
      await signOut();
      onSignedOut();
    } catch (error) {
      errorMessage = error instanceof Error ? error.message : "Could not sign out.";
    } finally {
      signingOut = false;
    }
  }

  function showTasks() {
    activeTab = "tasks";
    if (!tasksLoaded) void loadTasks();
  }
</script>

<main class="min-h-screen">
  <header class="border-b border-slate-200/80 bg-white/80">
    <div class="mx-auto flex max-w-6xl items-center justify-between gap-4 px-5 py-4 sm:px-8">
      <div class="flex items-center gap-3">
        <div class="grid size-10 place-items-center rounded-xl bg-emerald-800 text-white"><span class="font-semibold">E</span></div>
        <div>
          <p class="text-sm font-semibold tracking-wide text-emerald-950">EKDBOT</p>
          <p class="text-xs text-slate-500">Control Plane</p>
        </div>
      </div>
      <div class="flex items-center gap-3">
        <nav aria-label="Workspace sections" class="mr-1 flex items-center rounded-lg border border-slate-200 p-1">
          <button
            class={`rounded-md px-3 py-2 text-xs font-semibold transition ${activeTab === "chat" ? "bg-emerald-800 text-white" : "text-slate-600 hover:bg-slate-50"}`}
            aria-current={activeTab === "chat" ? "page" : undefined}
            onclick={() => (activeTab = "chat")}
            type="button"
          >Chat</button>
          <button
            class={`rounded-md px-3 py-2 text-xs font-semibold transition ${activeTab === "tasks" ? "bg-emerald-800 text-white" : "text-slate-600 hover:bg-slate-50"}`}
            aria-current={activeTab === "tasks" ? "page" : undefined}
            onclick={showTasks}
            type="button"
          >Task inbox</button>
        </nav>
        <span class="hidden max-w-56 truncate text-xs text-slate-600 sm:inline">{email}</span>
        <button
          class="rounded-lg border border-slate-200 px-3 py-2 text-xs font-medium text-slate-700 transition hover:bg-slate-50 disabled:opacity-60"
          disabled={signingOut}
          onclick={logout}
          type="button"
        >{signingOut ? "Signing out..." : "Sign out"}</button>
      </div>
    </div>
  </header>

  <div class="mx-auto max-w-6xl px-5 py-10 sm:px-8 sm:py-14">
    <div class="mb-8 flex flex-wrap items-end justify-between gap-4">
      <div>
        <p class="text-xs font-semibold uppercase tracking-[0.18em] text-emerald-700">Workspace</p>
        <h1 class="mt-2 text-3xl font-semibold tracking-tight text-slate-950">{activeTab === "chat" ? "Chat workspace" : "Task inbox"}</h1>
        <p class="mt-2 max-w-xl text-sm leading-6 text-slate-600">
          {activeTab === "chat"
            ? "Start a typed or voice conversation. Local workers handle coding responses and speech transcription."
            : "Capture and review work items in your EKDBot queue."}
        </p>
      </div>
      <div class="rounded-xl border border-emerald-100 bg-emerald-50 px-4 py-3">
        <p class="text-xs font-medium text-emerald-900">Session status</p>
        <p class="mt-1 flex items-center gap-2 text-sm font-semibold text-emerald-950">
          <span aria-hidden="true" class="size-2 rounded-full bg-emerald-500"></span>
          Signed in
        </p>
      </div>
    </div>

    {#if errorMessage}
      <div class="mb-6 flex items-start justify-between gap-4 rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-800" role="alert">
        <p>{errorMessage}</p>
        <button class="shrink-0 font-semibold underline" onclick={() => void loadTasks()} type="button">Retry</button>
      </div>
    {/if}

    {#if activeTab === "chat"}
      <ChatWorkspace />
    {:else}
      <div class="grid gap-6 lg:grid-cols-[minmax(0,1.35fr)_minmax(18rem,0.65fr)]">
        <TaskList
          {tasks}
          {loading}
          {loadingMore}
          {nextCursor}
          onRefresh={() => void loadTasks()}
          onLoadMore={() => void loadTasks(nextCursor, true)}
        />
        <TaskForm submitting={submittingTask} onCreate={submitTask} />
      </div>
      <footer class="mt-8 border-t border-slate-200 pt-5 text-xs leading-5 text-slate-500">The task inbox remains available for queued work items.</footer>
    {/if}
  </div>
</main>
