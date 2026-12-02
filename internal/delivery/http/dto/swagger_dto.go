package dto

// SwaggerErrorResponse documents the standard sanitized error JSON envelope.
type SwaggerErrorResponse struct {
	Success bool   `json:"success" example:"false"`
	Message string `json:"message" example:"invalid request payload"`
}

// SwaggerLivenessResponse documents GET /healthz response payload.
type SwaggerLivenessResponse struct {
	Status  string `json:"status" example:"ok"`
	Service string `json:"service" example:"multifinance-service"`
}

// SwaggerReadinessChecks documents dependency health statuses inside GET /readyz.
type SwaggerReadinessChecks struct {
	MySQL string `json:"mysql" example:"up"`
}

// SwaggerReadinessResponse documents GET /readyz response payload.
type SwaggerReadinessResponse struct {
	Status string                 `json:"status" example:"ready"`
	Checks SwaggerReadinessChecks `json:"checks"`
}

// SwaggerRegisterEnvelope documents POST /api/v1/auth/register response.
type SwaggerRegisterEnvelope struct {
	Success bool             `json:"success" example:"true"`
	Message string           `json:"message" example:"registration successful"`
	Data    RegisterResponse `json:"data"`
}

// SwaggerLoginEnvelope documents POST /api/v1/auth/login response.
type SwaggerLoginEnvelope struct {
	Success bool          `json:"success" example:"true"`
	Message string        `json:"message" example:"login successful"`
	Data    LoginResponse `json:"data"`
}

// SwaggerCustomerProfileEnvelope documents GET/PUT /api/v1/customers/{id} response.
type SwaggerCustomerProfileEnvelope struct {
	Success bool                    `json:"success" example:"true"`
	Message string                  `json:"message" example:"customer profile retrieved"`
	Data    CustomerProfileResponse `json:"data"`
}

// SwaggerUploadDocumentEnvelope documents POST /api/v1/customers/{id}/documents response.
type SwaggerUploadDocumentEnvelope struct {
	Success bool                   `json:"success" example:"true"`
	Message string                 `json:"message" example:"document uploaded successfully"`
	Data    UploadDocumentResponse `json:"data"`
}

// SwaggerCustomerLimitsEnvelope documents GET/PUT /api/v1/customers/{id}/limits response.
type SwaggerCustomerLimitsEnvelope struct {
	Success bool                   `json:"success" example:"true"`
	Message string                 `json:"message" example:"customer limits retrieved"`
	Data    CustomerLimitsResponse `json:"data"`
}

// SwaggerTransactionEnvelope documents POST/GET /api/v1/transactions single-item response.
type SwaggerTransactionEnvelope struct {
	Success bool                `json:"success" example:"true"`
	Message string              `json:"message" example:"transaction created successfully"`
	Data    TransactionResponse `json:"data"`
}

// SwaggerTransactionListEnvelope documents paginated GET /api/v1/transactions response.
type SwaggerTransactionListEnvelope struct {
	Success bool                  `json:"success" example:"true"`
	Message string                `json:"message" example:"transactions retrieved"`
	Data    []TransactionResponse `json:"data"`
	Meta    PaginationMeta        `json:"meta"`
}

// SwaggerPayInstallmentEnvelope documents POST /api/v1/transactions/{contract_number}/installments response.
type SwaggerPayInstallmentEnvelope struct {
	Success bool                   `json:"success" example:"true"`
	Message string                 `json:"message" example:"installment payment recorded successfully"`
	Data    PayInstallmentResponse `json:"data"`
}

// SwaggerInstallmentSummaryEnvelope documents GET /api/v1/transactions/{contract_number}/installments response.
type SwaggerInstallmentSummaryEnvelope struct {
	Success bool                       `json:"success" example:"true"`
	Message string                     `json:"message" example:"installment summary retrieved"`
	Data    InstallmentSummaryResponse `json:"data"`
}
