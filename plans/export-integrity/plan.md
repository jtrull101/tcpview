# Export integrity

Goal is to protect raw frames and prevent exports during pending or failed history reads.
Use exclusive file creation to preserve prior captures. Keep partial history inspectable and require a successful read to export it.

- [x] Reproduce permissive creation, collisions and incomplete rewind exports.
- [x] Gate exports and display availability. Create private files atomically.
- [x] Verify unit state transitions, real filesystem integration, successful exports, invalid states, burst input, read failure recovery, sustained export load and mutation coverage.

Open question is whether partial exports should later require an explicit opt-in.
