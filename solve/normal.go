package solve

import (
	"errors"

	"gonum.org/v1/gonum/mat"
)

// Term is a variable with its factor.
type Term struct {
	Index  int
	Factor float64
}

// Normal collects weighted linear equations as a normal matrix.
type Normal struct {
	size   int
	matrix *mat.SymDense
	right  []float64
}

// NewNormal returns an empty system.
func NewNormal(size int) *Normal {
	return &Normal{size, mat.NewSymDense(size, nil), make([]float64, size)}
}

// Add takes the equation sum(factor * x) = value; both sides are already divided by sigma.
func (n *Normal) Add(terms []Term, value float64) {
	for _, a := range terms {
		n.right[a.Index] += a.Factor * value
		for _, b := range terms {
			if a.Index <= b.Index {
				n.matrix.SetSym(a.Index, b.Index, n.matrix.At(a.Index, b.Index)+a.Factor*b.Factor)
			}
		}
	}
}

var errNotFinite = errors.New("the equations have no finite solution")

// cholesky factorizes the matrix; nil when an eigenvalue is not above threshold.
func (n *Normal) cholesky(threshold float64) *mat.Cholesky {
	diagonal := make([]float64, n.size)
	for i := range diagonal {
		diagonal[i] = n.matrix.At(i, i)
		n.matrix.SetSym(i, i, diagonal[i]-threshold)
	}
	var cholesky mat.Cholesky
	above := cholesky.Factorize(n.matrix)
	for i, d := range diagonal {
		n.matrix.SetSym(i, i, d)
	}
	if !above || !cholesky.Factorize(n.matrix) {
		return nil
	}
	return &cholesky
}

// Covariance inverts the matrix without its undetermined directions, the eigenvalues up to threshold. loose says
// how much of each unknown is undetermined.
func (n *Normal) Covariance(threshold float64) (covariance *mat.SymDense, loose []float64, err error) {
	// Every matrix here takes the square of the size in one piece, so none is made before it is needed.
	loose = make([]float64, n.size)
	if cholesky := n.cholesky(threshold); cholesky != nil {
		covariance = mat.NewSymDense(n.size, nil)
		_ = cholesky.InverseTo(covariance) // the error only says that the matrix is badly conditioned
		return covariance, loose, nil
	}
	var eigen mat.EigenSym
	if !eigen.Factorize(n.matrix, true) {
		return nil, nil, errNotFinite
	}
	vectors := eigen.RawQ()
	values := eigen.Values(nil)
	covariance = mat.NewSymDense(n.size, nil)
	column := make([]float64, n.size)
	for k, value := range values {
		mat.Col(column, k, vectors)
		if value > threshold {
			covariance.SymRankOne(covariance, 1/value, mat.NewVecDense(n.size, column))
			continue
		}
		for i, c := range column {
			loose[i] += c * c
		}
	}
	return covariance, loose, nil
}

// Redundancy is the part of an equation that the others control: 0 nothing checks it, 1 it has no influence.
func Redundancy(terms []Term, covariance mat.Symmetric) float64 {
	sum := 0.0
	for _, a := range terms {
		for _, b := range terms {
			sum += a.Factor * b.Factor * covariance.At(a.Index, b.Index)
		}
	}
	return 1 - sum
}
