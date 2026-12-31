# tcpview

Use tcpview to inspect a saved capture without elevated privileges, watch a local interface, or follow traffic from an SSH host. These instructions describe the source tree. Older releases may lack some flags.

## Choose a starting point

| Task | Command |
| --- | --- |
| [Inspect a saved capture](offline.md) | `tcpview -read trace.pcapng` |
| [Produce JSON without a terminal](offline.md#json-reports) | `tcpview -read trace.pcap -summary` |
| [Pick a local interface](capture.md) | `tcpview` |
| [Watch an SSH host](capture.md#remote-capture) | `tcpview -remote user@host` |
| [Check sustained capture performance](performance.md) | `make performance-history` |

## Build from a checkout

Install Go and the libpcap development headers for your system. Linux and macOS use libpcap. Windows live capture requires Npcap. See the [repository README](https://github.com/jtrull101/tcpview#building) for installation and platform details.

```fish
make build
./tcpview -version
./tcpview -read trace.pcapng
```

Use captures you are authorized to inspect. Live capture saves raw frames by default. Choose [retention settings](capture.md#retention) before starting a session.
