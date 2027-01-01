# System monitor

Beth Studio's task manager shows, on a single screen, how much the computer is using and how much of that belongs to each terminal. It measures Windows CPU, memory, GPU and disk, Beth Studio's own processes, the usage of each terminal, and the WSL distributions that are already running.

## How to use

There are two ways in, both with the mouse:

- In the Studio, click the **Tarefas** (Tasks) button (activity icon) in the tool row of the side panel. With the panel collapsed, the button moves to the tab bar. Its tooltip says: "Gerenciador de tarefas: memória, CPU, GPU, disco, consumo de cada terminal e do WSL" (Task manager: memory, CPU, GPU, disk, usage of each terminal and of WSL).
- In the tray icon, click **Sistema (CPU, memória, disco)** (System: CPU, memory, disk). See [Tray and supervision](Tray-and-supervision).

The panel opens titled **Gerenciador de tarefas** (Task manager). The header shows "ao vivo" (live) with the time of the last sample, how long collection took (in ms), how long Windows has been up, and how many processes exist. To leave, click the **X** (tooltip "Fechar", Close).

> Suggested screenshot: task manager open, with the Sistema, Beth Studio, Terminais and WSL sections.

It also works in the Studio opened from a browser (see [Phone and remote access](Phone-and-remote-access)), but it measures the PC where Beth Studio runs, not the browser's computer. The phone app does not have this screen; the **PC** tab of its **Painel** shows the 3 WSL2 processes that use the most CPU and memory (names and numbers only).

## What each section shows

### Sistema (System)

One card per metric, with the percentage in large type, the absolute value beside it, and a bar. The bar changes color with the load.

- **CPU**: percentage of the whole machine (all cores together are 100%), a graph of the last 60 seconds, and one bar per logical core.
- **Memória** (Memory): used out of total, plus "livre" (free) and "commit" (committed memory against the limit, which is RAM plus the page file).
- **GPU**: one card per adapter, with the utilization of the busiest engine (as in the Windows Task Manager), "dedicada" (dedicated) and "compartilhada" (shared) memory. With an NVIDIA card, temperature and VRAM usage read from `nvidia-smi` also appear. The adapter name comes from `nvidia-smi` when there is exactly one NVIDIA card and is marked "(provável)" (likely), because that match is a heuristic. Without the Windows counters and without `nvidia-smi`, the card shows "indisponível" (unavailable).
- **Disco C:** (Disk C:): space used, free and, when the Windows counters are available, activity ("ativo", active), "leitura" (read) and "escrita" (write). Without them, activity shows as "indisponível".

Today the disk card measures only drive `C:`.

### WSL2 (card inside Sistema)

When the WSL2 VM is running, the card shows memory in layers: what Linux uses ("Em uso no Linux", In use in Linux), what the VM takes in Windows ("Ocupa no Windows", Takes in Windows, which includes the Linux disk cache), and how much more it can grow up to the limit. It also shows the swap areas (zram, with the RAM it actually takes and the compression ratio, and a swap file or disk partition), a CPU graph of the last 60 seconds, and the distro's virtual disk. At the bottom, **Mais CPU agora** (Most CPU now) and **Mais memória agora** (Most memory now) list the 3 largest processes of the running distros. With WSL off, the card says "WSL2 desligado: não usa memória, CPU nem disco agora." (WSL2 off: not using memory, CPU or disk right now.)

### Beth Studio

A table with Beth Studio's own processes and the sum of their RAM, without the programs that run inside the terminals. The columns are **Componente** (Component), **PID**, memory (private working set), **Working set**, **CPU** and **GPU**. The components are the host (`bethstudio-host`), the terminal consoles (`OpenConsole`), the bridge, `bethstudio-web`, the window's WebView2 processes, and the old native window when it exists. A second host, if any, appears as "Outro host" (Other host).

### Terminais (Terminals)

One row per terminal, with **Título** (Title), **Tipo** (Type), **RAM**, **CPU** and **Proc.** (number of processes). RAM is the sum of the shell and everything it started. Click a column header to sort (by default, RAM from largest to smallest). Click anywhere else on the row (the arrow on the left) to expand it and see the 5 largest processes of that terminal (name, PID, RAM, CPU). Clicking the terminal name closes the panel and takes you to it ("Ir para o terminal N", Go to terminal N). A colored dot next to the name shows the quality of the match with the process. A label in the section header says whether every terminal was matched to a process or how many are "sem associação" (unmatched).

### WSL

One card per distribution, with state, WSL version, "padrão" (default) and load average. For running ones: memory, disk, and a table with the processes that weigh the most right now: the 15 largest in CPU together with the 15 largest in RAM. The columns are **Processo** (Process), **PID**, **CPU**, **RAM** and **Tempo** (Time, how long it has been open).

- **CPU** is the usage of the last 5 seconds, as a percentage of all the cores of the WSL2 VM (like the Windows Task Manager). The tooltip gives the value in cores. The first sample shows "–", because a rate needs two samples.
- Click **CPU** or **RAM** to sort. The default is CPU, and the choice is remembered.
- Under the name are the folder and, when known, the Studio terminal the process belongs to. Click the terminal name to go there. A terminal opened seconds ago can take up to 15 seconds to be recognized.
- Arguments appear shortened; the tooltip has the longer line. Values that look like passwords, tokens or keys are replaced with "•••".
- Three or more processes of the same program become one row with the sum of all of them, such as "node × 12". Click it to see the largest ones. A process that is heavy by itself (half a core or 1 GB) keeps its own row and is left out of the sum.
- **Mostrar mais** (Show more) lists the rest.

Stopped distributions appear as "Parada" (Stopped) and are never queried.

## How it measures

- **Collection.** One Windows call per second (`NtQuerySystemInformation`) covers every process and the CPU of each core. No process handle is opened. Memory comes from `GlobalMemoryStatusEx`; GPU and disk activity come from the performance counters (PDH). A typical collection takes about 20 ms, and the header shows the actual time.
- **WSL processes.** One command per distro reads `/proc/<pid>/stat` of every process, and the CPU is the difference in CPU time between two samples. The start time of each process is part of its identity, so a reused PID never inherits the old number. The previous sample goes to the command through standard input, so it can read the command line and folder of only the processes that matter. Nothing is installed or written in the distro, and it works with BusyBox. On a distro with about 600 processes the command costs about 50 ms of CPU every 5 seconds, the same as the `ps` it replaced.
- **RAM** is the private working set, the "Memory" column of the Windows Task Manager. The total working set and private bytes (commit) appear in the cell tooltip.
- **When it measures.** The panel polls once per second while it is open. When closed, it polls nothing, and the Go code stops sampling about 10 seconds after the last poll. `nvidia-smi` and WSL are queried in the background every 5 seconds, with a timeout.
- **Which process belongs to each terminal.** The shells are direct children of the host. The console title of each one is read by a throwaway helper process (the panel never attaches to a console in the main process), and that title is matched against the terminal title. The match tries the exact title, then the normalized title (without the agents' "working" symbols), and finally creation order, marked as estimated. Each row's label shows the kind of match ("Associação: ...", Match: ...).

## Details and limits

- **It does not wake WSL.** If there is no `vmmem` process, `wsl.exe` is not even called. The list of running distros is checked right before each query. There is a small race: a distro that stops exactly between the two checks can be started again by that query. WSL terminals appear in the table only on the Windows side (`wsl.exe`).
- **WSL2 distros share the same VM**, so each distro's "free" shows the VM, not just the distro.
- **Matching by title can be wrong** when terminals share the same title. In that case pairing is by order, and the row is marked as approximate or estimated.
- **Disk** measures only `C:`, and activity depends on the Windows counters.
- **GPU** can show as "indisponível" on machines without the counters or without `nvidia-smi`. The "(provável)" name is a guess.
- Disk collection has a 250 ms limit and, if it runs over, reuses the last sample so nothing hangs.
- **Hiding secrets is a best effort.** It recognizes option and variable names, known key formats, addresses with passwords and long random values. A short password passed as a plain argument, with no name next to it, cannot be recognized.
- The panel only reads. It does not end processes, and it does not start, stop or restart anything. To close a terminal, use the terminal menu (see [Terminals and tabs](Terminals-and-tabs)).

To understand where these processes come from, see [Persistent host and restore](Persistent-host-and-restore), [WSL](WSL) and [Architecture](Architecture).
