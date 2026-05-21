# fifo-holdings-calculator

A simple Go utility to calculate FIFO remaining holdings from a transactions CSV.

Optionally, it takes a YAML file for corporate actions (like splits/bonus). The tool processes the input and exports the resulting FIFO holdings to a new CSV.

## Usage

```bash
go run main.go --txns-file <path-to-transactions.csv> [--corporate-actions <path-to-corporate-actions.yaml>]
```

### Build and Run

```bash
go build -o fifo-holdings-calculator main.go
./fifo-holdings-calculator --txns-file <path-to-transactions.csv> [--corporate-actions <path-to-corporate-actions.yaml>]
```

## Output
The calculated FIFO holdings are exported to: `fifo_remaining_holdings.csv`



## Sample files:

**corporate-actions file**:
```yaml
corporate_actions:
  BEL:
    - type: split
      date: "2017-03-16"
      ratio: 10
    - type: bonus
      date: "2022-09-28"
      ratio: 2.0
  
  COCHINSHIP:
    - type: split
      date: "2024-01-10"
      ratio: 2
  ```

**txns file**:
```csv
Symbol,Execution date and time,Type,Quantity,Value
BEL,25-05-2023 02:30 PM,BUY,100,1000
BEL,26-05-2023 10:00 AM,SELL,50,500
COCHINSHIP,01-06-2023 11:00 AM,BUY,200,4000
```


