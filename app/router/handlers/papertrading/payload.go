package papertrading

import (
	"time"

	"github.com/andresbott/etna/internal/papertrading"
)

type scenarioPayload struct {
	ID          uint             `json:"id"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Totals      *totalsPayload   `json:"totals"`
	Problems    []problemPayload `json:"problems"`
	Warnings    []problemPayload `json:"warnings"`
}

type reportPayload struct {
	scenarioPayload
	Trades      []tradePayload      `json:"trades"`
	Instruments []instrumentPayload `json:"instruments"`
}

type totalsPayload struct {
	Invested   float64  `json:"invested"`
	Proceeds   float64  `json:"proceeds"`
	Value      float64  `json:"value"`
	Return     float64  `json:"return"`
	Annualized *float64 `json:"annualized"`
	Currency   string   `json:"currency"`
}

type problemPayload struct {
	Code         string  `json:"code"`
	InstrumentID uint    `json:"instrumentId"`
	Symbol       string  `json:"symbol"`
	Currency     string  `json:"currency"`
	Date         *string `json:"date"`
}

type tradePayload struct {
	ID           uint    `json:"id"`
	InstrumentID uint    `json:"instrumentId"`
	Symbol       string  `json:"symbol"`
	Currency     string  `json:"currency"`
	Type         string  `json:"type"`
	Date         string  `json:"date"`
	Quantity     float64 `json:"quantity"`
	Price        float64 `json:"price"`
	Amount       float64 `json:"amount"`
}

type instrumentPayload struct {
	InstrumentID   uint            `json:"instrumentId"`
	Symbol         string          `json:"symbol"`
	Name           string          `json:"name"`
	Currency       string          `json:"currency"`
	Invested       float64         `json:"invested"`
	Proceeds       float64         `json:"proceeds"`
	Realized       float64         `json:"realized"`
	Unrealized     float64         `json:"unrealized"`
	TotalReturn    float64         `json:"totalReturn"`
	Quantity       float64         `json:"quantity"`
	CostBasis      float64         `json:"costBasis"`
	Value          float64         `json:"value"`
	LastPrice      float64         `json:"lastPrice"`
	LastPriceDate  *string         `json:"lastPriceDate"`
	FirstTrade     *string         `json:"firstTrade"`
	LastTrade      *string         `json:"lastTrade"`
	ROI            *float64        `json:"roi"`
	Annualized     *float64        `json:"annualized"`
	AnnualizedMain *float64        `json:"annualizedMain"`
	OpenAnnualized *float64        `json:"openAnnualized"`
	Lots           []lotPayload    `json:"lots"`
	Problem        *problemPayload `json:"problem"` // when set, the numbers have no meaning
}

type lotPayload struct {
	OpenDate     string   `json:"openDate"`
	Quantity     float64  `json:"quantity"`
	OriginalQty  float64  `json:"originalQty"`
	CostPerShare float64  `json:"costPerShare"`
	CostBasis    float64  `json:"costBasis"`
	Value        float64  `json:"value"`
	Gain         float64  `json:"gain"`
	Annualized   *float64 `json:"annualized"`
}

type chartPayload struct {
	ScenarioID uint           `json:"scenarioId"`
	Name       string         `json:"name"`
	Points     []pointPayload `json:"points"`
}

type pointPayload struct {
	Date      string   `json:"date"`
	ReturnPct *float64 `json:"returnPct"`
}

type pricePayload struct {
	Price *float64 `json:"price"`
	Date  *string  `json:"date"`
}

// scenarioInput holds the fields of a new or changed scenario. A field that is not sent is nil.
type scenarioInput struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
}

type tradeInput struct {
	InstrumentID *uint    `json:"instrumentId"`
	Type         *string  `json:"type"`
	Date         *string  `json:"date"`
	Quantity     *float64 `json:"quantity"`
	Price        *float64 `json:"price"`
}

type recurringInput struct {
	InstrumentID uint    `json:"instrumentId"`
	Amount       float64 `json:"amount"`
	Start        string  `json:"start"`
	End          string  `json:"end"`
	Interval     string  `json:"interval"`
}

type copyInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Replace     []struct {
		From uint `json:"from"`
		To   uint `json:"to"`
	} `json:"replace"`
}

func dateText(t time.Time) string { return t.Format(time.DateOnly) }

func optionalDate(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := dateText(t)
	return &s
}

func toProblem(p papertrading.Problem) problemPayload {
	return problemPayload{
		Code: string(p.Code), InstrumentID: p.InstrumentID, Symbol: p.Symbol, Currency: p.Currency, Date: optionalDate(p.Date),
	}
}

func toProblems(in []papertrading.Problem) []problemPayload {
	out := make([]problemPayload, len(in))
	for i, p := range in {
		out[i] = toProblem(p)
	}
	return out
}

func toScenario(r papertrading.Report, mainCurrency string) scenarioPayload {
	out := scenarioPayload{
		ID: r.Scenario.ID, Name: r.Scenario.Name, Description: r.Scenario.Description,
		Problems: toProblems(r.Problems), Warnings: toProblems(r.Warnings),
	}
	if t := r.Totals; t != nil {
		out.Totals = &totalsPayload{
			Invested: t.Invested, Proceeds: t.Proceeds, Value: t.Value, Return: t.Return, Annualized: t.Annualized,
			Currency: mainCurrency,
		}
	}
	return out
}

func toTrade(t papertrading.Trade, inst papertrading.Instrument) tradePayload {
	return tradePayload{
		ID: t.ID, InstrumentID: t.InstrumentID, Symbol: inst.Symbol, Currency: inst.Currency, Type: string(t.Type),
		Date: dateText(t.Date), Quantity: t.Quantity, Price: t.Price, Amount: t.Amount(),
	}
}

func toReport(r papertrading.Report, mainCurrency string) reportPayload {
	out := reportPayload{
		scenarioPayload: toScenario(r, mainCurrency),
		Trades:          make([]tradePayload, len(r.Trades)),
		Instruments:     make([]instrumentPayload, len(r.Instruments)),
	}
	byID := map[uint]papertrading.Instrument{}
	for i, inst := range r.Instruments {
		byID[inst.ID] = inst.Instrument
		out.Instruments[i] = toInstrument(inst)
	}
	for i, t := range r.Trades {
		out.Trades[i] = toTrade(t, byID[t.InstrumentID])
	}
	return out
}

func toInstrument(r papertrading.InstrumentResult) instrumentPayload {
	out := instrumentPayload{
		InstrumentID: r.ID, Symbol: r.Symbol, Name: r.Name, Currency: r.Currency,
		Invested: r.Invested, Proceeds: r.Proceeds, Realized: r.Realized, Unrealized: r.Unrealized, TotalReturn: r.TotalReturn,
		Quantity: r.Quantity, CostBasis: r.CostBasis, Value: r.Value,
		LastPrice: r.LastPrice, LastPriceDate: optionalDate(r.LastPriceDate),
		FirstTrade: optionalDate(r.FirstTrade), LastTrade: optionalDate(r.LastTrade),
		ROI: r.ROI, Annualized: r.Annualized, AnnualizedMain: r.AnnualizedMain, OpenAnnualized: r.OpenAnnualized,
		Lots: make([]lotPayload, len(r.Lots)),
	}
	for i, l := range r.Lots {
		out.Lots[i] = lotPayload{
			OpenDate: dateText(l.OpenDate), Quantity: l.Quantity, OriginalQty: l.OriginalQty, CostPerShare: l.CostPerShare,
			CostBasis: l.CostBasis, Value: l.Value, Gain: l.Gain, Annualized: l.Annualized,
		}
	}
	if r.Problem != nil {
		p := toProblem(*r.Problem)
		out.Problem = &p
	}
	return out
}

func toChart(lines []papertrading.ChartLine) []chartPayload {
	out := make([]chartPayload, len(lines))
	for i, l := range lines {
		out[i] = chartPayload{ScenarioID: l.ScenarioID, Name: l.Name, Points: make([]pointPayload, len(l.Points))}
		for j, p := range l.Points {
			out[i].Points[j] = pointPayload{Date: dateText(p.Date), ReturnPct: p.ReturnPct}
		}
	}
	return out
}
