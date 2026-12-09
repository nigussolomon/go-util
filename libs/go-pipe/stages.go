package gopipe

// Pipeline is the optional, ordered preprocessing applied between pulling and
// mapping. Stages operate on coerced, schema-named records; mapping projects last.
type Pipeline struct {
	Stages []Stage `yaml:"stages" json:"stages"`
}

// Stage is one preprocessing step, discriminated by Type.
type Stage struct {
	Type       string           `yaml:"type" json:"type"` // anonymize|filter|dedupe|sort|group|derive|select
	Fields     []AnonymizeField `yaml:"fields" json:"fields"`
	Where      string           `yaml:"where" json:"where"`
	Key        FieldRef         `yaml:"key" json:"key"` // dedupe
	Keep       string           `yaml:"keep" json:"keep"`
	By         FieldRef         `yaml:"by" json:"by"` // sort, group
	Order      string           `yaml:"order" json:"order"`
	Aggregates []Aggregate      `yaml:"aggregates" json:"aggregates"`
	Name       string           `yaml:"name" json:"name"` // derive
	Expression string           `yaml:"expression" json:"expression"`
	Select     FieldRef         `yaml:"select" json:"select"`
}

// AnonymizeField configures one field's privacy strategy.
type AnonymizeField struct {
	Name      string `yaml:"name" json:"name"`
	Strategy  string `yaml:"strategy" json:"strategy"` // hash|mask|generalize|tokenize|suppress
	KeyRef    string `yaml:"keyRef" json:"keyRef"`     // hash salt (secret ref)
	MaskChars int    `yaml:"maskChars" json:"maskChars"`
	Preserve  string `yaml:"preserve" json:"preserve"` // domain for emails
	Bucket    string `yaml:"bucket" json:"bucket"`     // decade|month|year|range|prefix
	Drop      bool   `yaml:"drop" json:"drop"`         // remove the column entirely
}

// Aggregate is one grouped output column.
type Aggregate struct {
	Name  string `yaml:"name" json:"name"`
	Op    string `yaml:"op" json:"op"` // count|sum|avg|min|max|first|last|collect|count_distinct
	Field string `yaml:"field" json:"field"`
}
