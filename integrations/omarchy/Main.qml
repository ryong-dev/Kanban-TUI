// Active features for the Omarchy bar.
//
// The dotfiles installer symlinks this directory to
// ~/.config/omarchy/plugins/io.github.ryong256.kanban, so on the target
// machine the directory name IS the plugin id. Keep it in sync with the
// "id" in manifest.json.
//
// The bar shows how many ODD features have a task in progress; the tooltip
// lists them. The count is always taken with --all. The bar is one long-lived Quickshell
// process whose working directory has nothing to do with the project you are
// looking at, so kb's cwd-based project auto-detection would resolve against
// that arbitrary directory -- started from $HOME it resolves to no project at
// all. Across every registered project is the only reading that means
// anything from a status bar.

import QtQuick
import Quickshell
import Quickshell.Io
import qs.Commons
import qs.Ui

BarWidget {
  id: root
  moduleName: "io.github.ryong256.kanban"

  readonly property int refreshIntervalSec: {
    var seconds = parseInt(String(root.setting("refreshIntervalSec", 30)), 10)
    if (!isFinite(seconds)) seconds = 30
    return Math.max(5, Math.min(3600, seconds))
  }

  // Escape hatch for a session whose PATH does not reach kb: `go install`
  // honours GOBIN, so the binary is not always in ~/.local/bin.
  readonly property string kbCommand: String(root.setting("command", "kb"))
  readonly property bool hideWhenEmpty: root.setting("hideWhenEmpty", false) === true
  readonly property string icon: String(root.setting("icon", "󰄹"))

  // -1 until kb answers. "kb never reported" and "kb reported zero" are
  // different states and must not render the same way: an unreachable board
  // is a broken widget, an empty board is good news.
  property int openTasks: -1
  property string detail: ""
  // -1 when kb predates feature reporting: the widget then falls back to the
  // open-task tooltip instead of claiming nothing is in flight.
  property int activeFeatures: -1
  property string featureLines: ""

  readonly property bool known: root.openTasks >= 0
  readonly property bool reportsFeatures: root.activeFeatures >= 0
  readonly property bool empty: root.reportsFeatures ? root.activeFeatures === 0 : root.openTasks === 0
  readonly property bool shown: root.known && !(root.empty && root.hideWhenEmpty)

  function refresh() {
    if (!countProcess.running) countProcess.running = true
  }

  // `kb count --json` prints waybar's shape: text/alt/class/tooltip, plus
  // active_features and features. text and tooltip still carry the open-task
  // count; "class" is waybar CSS with no meaning in Quickshell.
  function apply(payload) {
    var raw = String(payload || "").trim()
    if (raw === "") {
      root.clear()
      return
    }

    try {
      var parsed = JSON.parse(raw)
      var count = parseInt(String(parsed.text), 10)
      if (!isFinite(count)) {
        root.clear()
        return
      }
      root.openTasks = count
      root.detail = String(parsed.tooltip || "")

      var active = parseInt(String(parsed.active_features), 10)
      root.activeFeatures = isFinite(active) ? active : -1
      var lines = []
      var features = Array.isArray(parsed.features) ? parsed.features : []
      for (var i = 0; i < features.length; i++) {
        var f = features[i]
        var line = String(f.title || f.id) + " " + f.done + "/" + f.total
        if (f.active) line += " — " + f.active
        lines.push(line)
      }
      root.featureLines = lines.join("\n")
    } catch (error) {
      console.warn(root.moduleName, "ignoring unparseable kb output:", raw)
      root.clear()
    }
  }

  function clear() {
    root.openTasks = -1
    root.detail = ""
    root.activeFeatures = -1
    root.featureLines = ""
  }

  function openBoard() {
    if (!root.bar) return
    // Focuses the board when a window is already up instead of stacking a
    // second terminal on every click.
    root.bar.run("omarchy-launch-or-focus-tui kb-view")
  }

  visible: root.shown
  implicitWidth: root.shown ? indicator.implicitWidth : 0
  implicitHeight: root.shown ? indicator.implicitHeight : 0

  Timer {
    interval: root.refreshIntervalSec * 1000
    repeat: true
    running: true
    triggeredOnStart: true
    onTriggered: root.refresh()
  }

  Process {
    id: countProcess
    command: [root.kbCommand, "count", "--json", "--all"]
    running: false

    // Read the answer off stdout alone. A missing or failing kb writes
    // nothing usable there, and `apply` already treats that as unknown, so
    // there is no need to race the exit code against the draining stream.
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: root.apply(text)
    }
  }

  // The bar shows the icon and the number of features in flight. The open
  // task total stays off the bar: it has no notion of the project in front
  // of you and only ever reads as a debt counter that never visibly drops.
  // Active features are a handful and move as work lands, so they earn the
  // space. A kb too old to report features gets the icon alone.
  WidgetButton {
    id: indicator
    bar: root.bar
    text: root.reportsFeatures && root.activeFeatures > 0
      ? root.icon + " " + root.activeFeatures
      : root.icon
    tooltipText: {
      if (root.reportsFeatures) {
        var tasks = root.openTasks + " open tasks"
        if (root.activeFeatures === 0) return "No active features\n" + tasks
        var head = root.activeFeatures === 1 ? "1 active feature" : root.activeFeatures + " active features"
        return head + "\n" + root.featureLines + "\n" + tasks
      }
      if (root.empty) return "No open tasks"
      var legacy = root.openTasks + " open tasks"
      return root.detail !== "" ? legacy + "\n" + root.detail : legacy
    }
    dimmed: root.empty
    fixedHeight: root.barSize
    onPressed: function(mouseButton) { root.openBoard() }
  }
}
