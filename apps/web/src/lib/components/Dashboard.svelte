<script lang="ts">
  import { createTask, listTasks, signOut } from "../api";
  import type { CreateTaskInput, Task } from "../types";
  import BackgroundWork from "./BackgroundWork.svelte";
  import ChatWorkspace from "./ChatWorkspace.svelte";
  import TaskForm from "./TaskForm.svelte";
  import TaskList from "./TaskList.svelte";

  let { email, onSignedOut }: {
    email: string;
    onSignedOut: () => void;
  } = $props();

  let tasks = $state<Task[]>([]);
  let activeTab = $state<"chat" | "tasks" | "background">("chat");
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

  function selectTab(tab: "chat" | "tasks" | "background") {
    activeTab = tab;
    errorMessage = "";
    if (tab === "tasks" && !tasksLoaded) void loadTasks();
  }
</script>

<main class="flex h-dvh min-h-[34rem] flex-col overflow-hidden bg-slate-50">
  <header class="z-10 shrink-0 border-b border-slate-200 bg-white">
    <div class="flex w-full items-center justify-between gap-3 px-4 py-3 sm:px-6 lg:px-8">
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
            onclick={() => selectTab("chat")}
            type="button"
          >Chat</button>
          <button
            class={`rounded-md px-3 py-2 text-xs font-semibold transition ${activeTab === "tasks" ? "bg-emerald-800 text-white" : "text-slate-600 hover:bg-slate-50"}`}
            aria-current={activeTab === "tasks" ? "page" : undefined}
            onclick={() => selectTab("tasks")}
            type="button"
          >Inbox</button>
          <button
            class={`rounded-md px-3 py-2 text-xs font-semibold transition ${activeTab === "background" ? "bg-emerald-800 text-white" : "text-slate-600 hover:bg-slate-50"}`}
            aria-current={activeTab === "background" ? "page" : undefined}
            onclick={() => selectTab("background")}
            title="Background work"
            type="button"
          >Work</button>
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

  <div class="flex min-h-0 flex-1 flex-col px-4 py-4 sm:px-6 lg:px-8">
    <div class="mb-3 flex shrink-0 flex-wrap items-center justify-between gap-3">
      <div>
        <p class="text-[11px] font-semibold uppercase tracking-[0.18em] text-emerald-700">Workspace</p>
        <h1 class="mt-1 text-2xl font-semibold tracking-tight text-slate-950">
          {activeTab === "chat" ? "Chat" : activeTab === "tasks" ? "Task inbox" : "Background work"}
        </h1>
        <p class="mt-1 max-w-3xl text-sm leading-5 text-slate-600">
          {activeTab === "chat"
            ? "Talk with your local assistants. Send a message or start speaking; your conversation stays here."
            : activeTab === "tasks"
              ? "Capture and review work items. Items here are stored for planning and are not run automatically."
              : "Queue assistant requests, then follow their status and response while the worker processes them."}
        </p>
      </div>
    </div>

    {#if errorMessage}
      <div class="mb-3 flex shrink-0 items-start justify-between gap-4 rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-800" role="alert">
        <p>{errorMessage}</p>
        {#if activeTab === "tasks"}
          <button class="shrink-0 font-semibold underline" onclick={() => void loadTasks()} type="button">Retry</button>
        {/if}
      </div>
    {/if}

    {#if activeTab === "chat"}
      <ChatWorkspace />
    {:else if activeTab === "tasks"}
      <div class="min-h-0 flex-1 overflow-y-auto">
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
        <footer class="mt-8 border-t border-slate-200 pt-5 text-xs leading-5 text-slate-500">
          Items in this inbox are for capture and planning. Use Background work to request an assistant-generated response.
        </footer>
      </div>
    {:else}
      <BackgroundWork />
    {/if}
  </div>
</main>
