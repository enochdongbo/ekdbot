<script lang="ts">
  import { onMount } from "svelte";
  import { APIError, getSession } from "../lib/api";
  import ConnectionIssue from "../lib/components/ConnectionIssue.svelte";
  import Dashboard from "../lib/components/Dashboard.svelte";
  import SignInForm from "../lib/components/SignInForm.svelte";

  type Mode = "checking" | "signed-out" | "signed-in" | "error";
  let mode = $state<Mode>("checking");
  let email = $state("");
  let errorMessage = $state("");

  onMount(() => {
    void loadSession();
  });

  async function loadSession() {
    mode = "checking";
    errorMessage = "";
    try {
      const session = await getSession();
      email = session.email;
      mode = "signed-in";
    } catch (error) {
      if (error instanceof APIError && error.status === 401) {
        mode = "signed-out";
        return;
      }
      errorMessage = error instanceof Error ? error.message : "Could not check your sign-in session.";
      mode = "error";
    }
  }

  function signedOut() {
    email = "";
    mode = "signed-out";
  }
</script>

<svelte:head>
  <title>EKDBot Control Plane</title>
  <meta name="description" content="A secure local-model chat workspace and task inbox for EKDBot." />
</svelte:head>

{#if mode === "checking"}
  <main class="grid min-h-screen place-items-center px-6">
    <p class="text-sm text-slate-600">Checking your secure session...</p>
  </main>
{:else if mode === "signed-out"}
  <main class="relative grid min-h-screen place-items-center overflow-hidden px-5 py-12">
    <div aria-hidden="true" class="pointer-events-none absolute -right-36 -top-40 size-[34rem] rounded-full bg-emerald-100/70 blur-3xl"></div>
    <div aria-hidden="true" class="pointer-events-none absolute -bottom-48 -left-36 size-[32rem] rounded-full bg-amber-100/60 blur-3xl"></div>
    <SignInForm />
  </main>
{:else if mode === "signed-in"}
  <Dashboard {email} onSignedOut={signedOut} />
{:else}
  <ConnectionIssue message={errorMessage} onRetry={() => void loadSession()} />
{/if}
