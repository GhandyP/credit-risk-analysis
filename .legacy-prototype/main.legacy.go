package main

import (
	"context"
	"log"
	"os"

	"github.com/GhandyP/adk-go-enterprise-cookbook/internal/adkhelper"
)

func main() {
	if err := adkhelper.Run(
		context.Background(),
		os.Args[1:],
		"case_65_credit_risk_analysis",
		"A text-only starting point for credit-risk analysis.",
		"Analyze the financial evidence supplied by the user for credit-risk indicators. Show ratio inputs when provided, list missing data, and never approve or deny credit.",
	); err != nil {
		log.Fatal(err)
	}
}
