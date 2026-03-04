# Notes

- analizza <https://docs.github.com/en/copilot/reference/customization-cheat-sheet> per verificare se ci sono altri spunti per migliorare il funzionamento dell'agente copilot, crea un file di analisi a riguardo
- migra a <https://pkg.go.dev/charm.land/lipgloss/v2>
- inserisci il funzionamento in una TUI utilizzando <https://pkg.go.dev/charm.land/bubbletea/v2>. Struttura:
  - sinistra: elenco file e directory navigabile
  - centro:
    - in alto: flusso di lavoro attuale
    - in basso, se abilitato: visualizzazione dei log
  - destra:
    - in alto: elenco file modificati
    - in basso: mostrare la configurazione attuale e altre informazioni di stato dell'agente
