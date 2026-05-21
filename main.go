package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"log"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	TransactionDateFormat     = "02-01-2006 03:04 PM"
	CorporateActionDateFormat = "2006-01-02"
	RoundingPrecision         = 4
	CSVExportFileName         = "fifo_remaining_holdings.csv"
)

// CorporateAction represents a corporate action (split or bonus)
type CorporateAction struct {
	Type  string    `json:"type"`
	Date  time.Time `json:"date"`
	Ratio float64   `json:"ratio"`
}

// Lot represents a single purchase lot in the FIFO queue
type Lot struct {
	Date  time.Time
	Qty   float64
	Price float64
}

// Holding represents a holding in the final result
type Holding struct {
	Symbol          string
	AcquisitionDate time.Time
	Quantity        float64
	BuyPrice        float64
	InvestedValue   float64
}

// HoldingData contains aggregated holding information per symbol
type HoldingData struct {
	Holdings []Holding
	TotalQty float64
	AvgPrice float64
}

func loadCorporateActions(yamlPath string) (map[string][]CorporateAction, error) {
	if yamlPath == "" {
		log.Println("Corporate Actions file is not provided. Proceeding with empty actions...")
		return make(map[string][]CorporateAction), nil
	}

	// Check if the file exists
	info, err := os.Stat(yamlPath)
	if os.IsNotExist(err) || info.Size() == 0 {
		log.Println("Corporate Actions file does not exist. Proceeding with empty actions...")
		return make(map[string][]CorporateAction), nil
	}

	data, err := os.ReadFile(yamlPath)
	if err != nil {
		return nil, fmt.Errorf("error reading YAML file: %w", err)
	}

	type ActionData struct {
		Type  string  `yaml:"type"`
		Date  string  `yaml:"date"`
		Ratio float64 `yaml:"ratio"`
	}

	type CorporateActionsYAML struct {
		CorporateActions map[string][]ActionData `yaml:"corporate_actions"`
	}

	var yamlData CorporateActionsYAML
	err = yaml.Unmarshal(data, &yamlData)
	if err != nil {
		return nil, fmt.Errorf("error parsing YAML file: %w", err)
	}

	result := make(map[string][]CorporateAction)

	for symbol, actions := range yamlData.CorporateActions {
		for _, action := range actions {
			parsedDate, err := time.Parse(CorporateActionDateFormat, action.Date)
			if err != nil {
				return nil, fmt.Errorf("error parsing date for %s: %w", symbol, err)
			}

			result[symbol] = append(result[symbol], CorporateAction{
				Type:  action.Type,
				Date:  parsedDate,
				Ratio: action.Ratio,
			})
		}
	}

	return result, nil
}

func round(value float64, decimals int) float64 {
	multiplier := 1.0
	for i := 0; i < decimals; i++ {
		multiplier *= 10
	}
	return float64(int64(value*multiplier+0.5)) / multiplier
}

// applySplit modifies the FIFO queue for a stock split
func applySplit(queue []*Lot, ratio float64) {
	for _, lot := range queue {
		lot.Qty *= ratio
		lot.Price = round(lot.Price/ratio, RoundingPrecision)
	}
}

// applyBonus creates new FIFO lots for bonus shares
func applyBonus(queue *[]*Lot, ratio float64, actionDate time.Time) {
	var bonusLots []*Lot

	for _, lot := range *queue {
		bonusQty := int64(lot.Qty * ratio)

		if bonusQty <= 0 {
			continue
		}

		bonusLots = append(bonusLots, &Lot{
			Date:  actionDate,
			Qty:   float64(bonusQty),
			Price: 0.0,
		})
	}

	*queue = append(*queue, bonusLots...)
}

func applyCorporateAction(queue []*Lot, action CorporateAction) {
	switch action.Type {
	case "split":
		applySplit(queue, action.Ratio)
	case "bonus":
		applyBonus(&queue, action.Ratio, action.Date)
	}
}

// applyPendingActions applies all corporate actions due before txnDate
func applyPendingActions(queue []*Lot, actions []CorporateAction, actionIndex int, txnDate time.Time) (int, []*Lot) {
	for actionIndex < len(actions) && (txnDate.After(actions[actionIndex].Date) || txnDate.Equal(actions[actionIndex].Date)) {
		applyCorporateAction(queue, actions[actionIndex])
		actionIndex++
	}
	return actionIndex, queue
}

func calculateFIFOHoldings(csvPath string, corporateActions map[string][]CorporateAction) (map[string]*HoldingData, error) {
	file, err := os.Open(csvPath)
	if err != nil {
		return nil, fmt.Errorf("error opening CSV file: %w", err)
	}
	defer file.Close()

	reader := csv.NewReader(file)
	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("error reading CSV file: %w", err)
	}

	if len(records) == 0 {
		return nil, fmt.Errorf("CSV file is empty")
	}

	// parse headers
	headers := records[0]
	for i := range headers {
		headers[i] = strings.TrimSpace(headers[i])
	}

	// find column indices
	var symbolIdx, dateIdx, typeIdx, qtyIdx, valueIdx int
	for i, h := range headers {
		switch h {
		case "Symbol":
			symbolIdx = i
		case "Execution date and time":
			dateIdx = i
		case "Type":
			typeIdx = i
		case "Quantity":
			qtyIdx = i
		case "Value":
			valueIdx = i
		}
	}

	// group transactions by symbol
	symbolTransactions := make(map[string][]map[string]any)

	for _, record := range records[1:] {
		symbol := strings.TrimSpace(record[symbolIdx])
		dateStr := strings.TrimSpace(record[dateIdx])
		txnType := strings.ToUpper(strings.TrimSpace(record[typeIdx]))
		qtyStr := strings.TrimSpace(record[qtyIdx])
		valueStr := strings.TrimSpace(record[valueIdx])

		txnDate, err := time.Parse(TransactionDateFormat, dateStr)
		if err != nil {
			log.Printf("Warning: error parsing date %s: %v", dateStr, err)
			continue
		}

		qty, err := strconv.ParseFloat(qtyStr, 64)
		if err != nil {
			log.Printf("Warning: error parsing quantity %s: %v", qtyStr, err)
			continue
		}

		value, err := strconv.ParseFloat(valueStr, 64)
		if err != nil {
			log.Printf("Warning: error parsing value %s: %v", valueStr, err)
			continue
		}

		symbolTransactions[symbol] = append(symbolTransactions[symbol], map[string]any{
			"date":  txnDate,
			"type":  txnType,
			"qty":   qty,
			"value": value,
		})
	}

	// sort txns by date for each symbol
	for _, txns := range symbolTransactions {
		sort.Slice(txns, func(i, j int) bool {
			return txns[i]["date"].(time.Time).Before(txns[j]["date"].(time.Time))
		})
	}

	results := make(map[string]*HoldingData)

	for symbol, txns := range symbolTransactions {
		var fifoQueue []*Lot

		actions, exists := corporateActions[symbol]
		if exists {
			sort.Slice(actions, func(i, j int) bool {
				return actions[i].Date.Before(actions[j].Date)
			})
		}

		actionIndex := 0

		for _, txn := range txns {
			txnDate := txn["date"].(time.Time)
			txnType := txn["type"].(string)
			qty := txn["qty"].(float64)
			value := txn["value"].(float64)

			var updatedQueue []*Lot
			actionIndex, updatedQueue = applyPendingActions(fifoQueue, actions, actionIndex, txnDate)
			fifoQueue = updatedQueue

			pricePerShare := round(value/qty, RoundingPrecision)

			switch txnType {
			case "BUY":
				fifoQueue = append(fifoQueue, &Lot{
					Date:  txnDate,
					Qty:   qty,
					Price: pricePerShare,
				})
			case "SELL":
				remainingSellQty := qty

				for remainingSellQty > 0 {
					if len(fifoQueue) == 0 {
						return nil, fmt.Errorf("%s: Sell quantity exceeds holdings on %s", symbol, txnDate.Format(CorporateActionDateFormat))
					}

					oldestLot := fifoQueue[0]

					if oldestLot.Qty <= remainingSellQty {
						remainingSellQty -= oldestLot.Qty
						fifoQueue = fifoQueue[1:]
					} else {
						oldestLot.Qty -= remainingSellQty
						remainingSellQty = 0
					}
				}
			}
		}

		for actionIndex < len(actions) {
			action := actions[actionIndex]
			applyCorporateAction(fifoQueue, action)
			actionIndex++
		}

		// build final holdings
		var holdings []Holding
		totalQty := 0.0
		totalCost := 0.0

		for _, lot := range fifoQueue {
			investedValue := round(lot.Qty*lot.Price, RoundingPrecision)

			holdings = append(holdings, Holding{
				Symbol:          symbol,
				AcquisitionDate: lot.Date,
				Quantity:        lot.Qty,
				BuyPrice:        round(lot.Price, RoundingPrecision),
				InvestedValue:   investedValue,
			})

			totalQty += lot.Qty
			totalCost += investedValue
		}

		avgPrice := 0.0
		if totalQty > 0 {
			avgPrice = round(totalCost/totalQty, RoundingPrecision)
		}

		results[symbol] = &HoldingData{
			Holdings: holdings,
			TotalQty: totalQty,
			AvgPrice: avgPrice,
		}
	}

	return results, nil
}

func printResults(results map[string]*HoldingData) {
	// sort scrips for consistent output
	var symbols []string
	for symbol := range results {
		symbols = append(symbols, symbol)
	}
	sort.Strings(symbols)

	for _, symbol := range symbols {
		data := results[symbol]

		fmt.Println(strings.Repeat("=", 100))
		fmt.Printf("SYMBOL: %s\n", symbol)
		fmt.Printf("TOTAL REMAINING QTY: %.2f\n", data.TotalQty)
		fmt.Printf("WEIGHTED AVG BUY PRICE: ₹%.2f\n", data.AvgPrice)
		fmt.Println(strings.Repeat("=", 100))

		if len(data.Holdings) == 0 {
			fmt.Printf("No holdings remaining\n\n")
			continue
		}

		// Print table header
		fmt.Printf("%-15s %-15s %-15s %-15s %-20s\n",
			"acquisition_date", "quantity", "buy_price", "invested_value", "symbol")
		fmt.Println(strings.Repeat("-", 80))

		// Print rows
		for _, h := range data.Holdings {
			fmt.Printf("%-15s %-15.2f %-15.2f %-15.2f %-20s\n",
				h.AcquisitionDate.Format(CorporateActionDateFormat),
				h.Quantity,
				h.BuyPrice,
				h.InvestedValue,
				h.Symbol)
		}
		fmt.Println()
	}
}

// exportToCSV exports results to a CSV file
func exportToCSV(results map[string]*HoldingData, outputPath string) error {
	file, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("error creating output file: %w", err)
	}
	defer file.Close()

	writer := csv.NewWriter(file)
	defer writer.Flush()

	// Write header
	header := []string{"symbol", "acquisition_date", "quantity", "buy_price", "invested_value"}
	if err := writer.Write(header); err != nil {
		return fmt.Errorf("error writing header: %w", err)
	}

	// Sort symbols for consistent output
	var symbols []string
	for symbol := range results {
		symbols = append(symbols, symbol)
	}
	sort.Strings(symbols)

	// Write data
	for _, symbol := range symbols {
		data := results[symbol]
		for _, lot := range data.Holdings {
			record := []string{
				lot.Symbol,
				lot.AcquisitionDate.Format(CorporateActionDateFormat),
				fmt.Sprintf("%.2f", lot.Quantity),
				fmt.Sprintf("%.2f", lot.BuyPrice),
				fmt.Sprintf("%.2f", lot.InvestedValue),
			}
			if err := writer.Write(record); err != nil {
				return fmt.Errorf("error writing record: %w", err)
			}
		}
	}

	fmt.Printf("\nCSV exported to: %s\n", outputPath)
	return nil
}

func main() {
	var txnsFile, corporateActionsFile string
	flag.StringVar(&txnsFile, "txns-file", "", "Path to the CSV file containing transaction data")
	flag.StringVar(&corporateActionsFile, "corporate-actions", "", "Path to the YAML file containing corporate actions (optional)")

	// Define usage message
	flag.Usage = func() {
		log.Printf("Usage: %s [options]", os.Args[0])
		log.Println("Options:")
		flag.PrintDefaults()
	}

	flag.Parse()

	if txnsFile == "" {
		log.Fatalln("The --txns-file flag is required")
	}

	// Load corporate actions
	corporateActions, err := loadCorporateActions(corporateActionsFile)
	if err != nil {
		log.Fatalf("Error loading corporate actions: %v", err)
	}

	// calc fifo holdings
	results, err := calculateFIFOHoldings(txnsFile, corporateActions)
	if err != nil {
		log.Fatalf("Error calculating FIFO holdings: %v", err)
	}

	printResults(results)

	if err := exportToCSV(results, CSVExportFileName); err != nil {
		log.Fatalf("Error exporting to CSV: %v", err)
	}
}
