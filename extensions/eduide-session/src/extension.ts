import * as vscode from "vscode";
import { AgentClient, approveTarget, linkTarget, noticeText, plainText, type Notice } from "./agent";
import { GitRewrite } from "./git";

let client: AgentClient | undefined;

function show(client: () => AgentClient | undefined, n: Notice) {
  if (n.kind === "info") {
    const text = n.at ? `${plainText(n.message)} (until ${new Date(n.at).toLocaleTimeString()})` : noticeText(n, vscode.env.language);
    const target = linkTarget(n);
    if (!target) {
      void vscode.window.showInformationMessage(text);
      return;
    }
    const open = "Open link";
    void vscode.window.showInformationMessage(text, open).then((choice) => {
      if (choice === open) {
        void vscode.env.openExternal(vscode.Uri.parse(target));
      }
    });
    return;
  }
  const text = n.at ? `${n.message} (until ${new Date(n.at).toLocaleTimeString()})` : n.message;
  if (n.kind === "git-approval") {
    const approve = "Approve";
    void vscode.window.showWarningMessage(text, approve).then((choice) => {
      // The link opens in the browser tab of the user, never in a frame of this IDE: code in the session could cover a frame.
      const target = approveTarget(n);
      if (choice === approve && target) {
        void vscode.env.openExternal(vscode.Uri.parse(target));
      }
    });
    return;
  }
  const action = "I am still here";
  void vscode.window.showWarningMessage(text, action).then((choice) => {
    if (choice === action) {
      void client()?.heartbeat(true);
    }
  });
}

export function activate(context: vscode.ExtensionContext) {
  // Loopback only: launch data never comes from anywhere else.
  const baseUrl = "http://127.0.0.1:8082";
  const git = new GitRewrite({ baseUrl, log: (m) => console.warn(`eduide-session: ${m}`) });
  const c = new AgentClient({
    baseUrl,
    onNotice: (n) => show(() => client, n),
    store: context.globalState,
    beforeExpose: () => git.sync(),
  });
  client = c;
  c.start();
  void c.milestone("plugin-host-started");
  if (vscode.workspace.workspaceFolders?.length) {
    void c.milestone("workspace-ready");
  }

  const beat = () => void c.heartbeat();
  context.subscriptions.push(
    vscode.commands.registerCommand("dataBridge.getEnv", (keys: unknown) =>
      Array.isArray(keys) ? c.getEnv(keys.map(String)) : {},
    ),
    vscode.commands.registerCommand("dataBridge.getEnvState", () => c.getEnvState()),
    vscode.workspace.onDidChangeWorkspaceFolders(() => {
      if (vscode.workspace.workspaceFolders?.length) {
        void c.milestone("workspace-ready");
      }
    }),
    vscode.workspace.onDidChangeTextDocument((e) => {
      // Output channels and similar are not user input.
      if (e.document.uri.scheme === "file" || e.document.uri.scheme === "untitled") {
        beat();
      }
    }),
    vscode.window.onDidChangeTextEditorSelection(beat),
    vscode.window.onDidChangeActiveTextEditor(beat),
    vscode.window.onDidChangeWindowState((s) => s.focused && beat()),
  );
}

export async function deactivate() {
  await client?.stop();
  client = undefined;
}
