export type Limits = { max_running: number; idle_minutes: number; memory_mb: number; cpus: number };

export type AppState = {
  setup_required: boolean;
  authenticated: boolean;
  onboarding_done: boolean;
  locale: string;
};

export type SystemInfo = {
  docker_ok: boolean;
  docker_error: string;
  agent_image: string;
  agent_image_ok: boolean;
  claude_ok: boolean;
  github_ssh_ok: boolean;
  github_token_ok: boolean;
  telegram_ok: boolean;
  projects: number;
  onboarding_done: boolean;
  limits: Limits;
};

export type Settings = {
  locale: string;
  git_author_name: string;
  git_author_email: string;
  default_model: string;
  default_effort: string;
  public_url: string;
  preview_domain: string;
  preview_ttl_hours: number;
  limits: Limits;
  claude_ok: boolean;
  github_login: string;
  github_token_ok: boolean;
  github_ssh_ok: boolean;
  github_ssh_public: string;
};

export type Project = {
  id: number;
  name: string;
  description: string;
  repo_url: string;
  default_branch: string;
  setup_script: string;
  instructions: string;
  docker_enabled: boolean;
  model: string;
  effort: string;
  server_ids: number[];
  mcp_ids: number[];
  secret_ids: number[];
  created_at: number;
  updated_at: number;
};

export type Server = {
  id: number;
  name: string;
  host: string;
  port: number;
  username: string;
  key_id: number;
  key_name: string;
  description: string;
};

export type SSHKey = {
  id: number;
  name: string;
  public_key: string;
  fingerprint: string;
  used_by: string[];
  created_at: number;
};

export type MCPServer = {
  id: number;
  name: string;
  transport: "stdio" | "http" | "sse";
  command: string;
  args: string[];
  env: Record<string, string>;
  url: string;
  headers: Record<string, string>;
  global: boolean;
  enabled: boolean;
  description: string;
};

export type SessionStatus = "provisioning" | "ready" | "working" | "failed";

export type Session = {
  id: number;
  project_id: number;
  project_name: string;
  title: string;
  status: SessionStatus;
  error: string;
  container_state: "none" | "running" | "stopped";
  claude_session_id: string;
  tg_thread_id: number;
  pr_url: string;
  model: string;
  effort: string;
  wait_until: number;
  wait_reason: "" | "limit" | "retry" | "restart";
  total_cost_usd: number;
  queued_prompts: number;
  created_at: number;
  updated_at: number;
  last_activity_at: number;
};

export type SessionEvent = {
  id: number;
  session_id: number;
  kind: "prompt" | "claude" | "status" | "error" | "turn" | "upload" | "preview" | "image";
  payload: any; // eslint-disable-line @typescript-eslint/no-explicit-any
  created_at: number;
};

export type TelegramStatus = {
  configured: boolean;
  running: boolean;
  bot_username: string;
  chat_id: number;
  chat_title: string;
  bound: boolean;
  bind_code?: string;
  error?: string;
};

export type ClaudeLoginState = {
  phase: "idle" | "starting" | "awaiting_code" | "verifying" | "done" | "error";
  url?: string;
  error?: string;
  output?: string;
};

export type RepoInfo = { full_name: string; default_branch: string; private: boolean; description: string };

export type Preview = {
  id: number;
  session_id: number;
  port: number;
  name: string;
  slug: string;
  url: string;
  expires_at: number;
};

export type Secret = {
  id: number;
  name: string;
  description: string;
  project_ids: number[];
  used_by: string[];
  created_at: number;
  updated_at: number;
};
